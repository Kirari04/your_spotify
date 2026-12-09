package maintenancerpc

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/enrichment"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"github.com/Kirari04/your_spotify/internal/updatecheck"
)

func TestMaintenanceRequiresCurrentSessionAdmin(t *testing.T) {
	db := testStore(t)
	ctx := t.Context()
	var user storedb.User
	must(t, db.Write(ctx, func(tx *storage.Tx) (err error) {
		user, err = tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "fixture-admin", Admin: true})
		return err
	}))
	signedIn := false
	svc := New(db, enrichment.New(db, nil, nil, nil, nil), nil, func(context.Context) (int64, error) {
		if !signedIn {
			return 0, connect.NewError(connect.CodeUnauthenticated, "sign in to continue")
		}
		return user.ID, nil
	}, nil)
	apply := func(confirmed bool) error {
		_, err := svc.ApplyISRCMerge(ctx, &yourspotifyv1.ApplyISRCMergeRequest{Confirmed: confirmed})
		return err
	}
	check := func(want connect.Code, errs ...error) {
		t.Helper()
		for i, err := range errs {
			if err == nil || connect.CodeOf(err) != want {
				t.Errorf("call %d: want %v, got %v", i, want, err)
			}
		}
	}
	checkBoundary := func(want connect.Code) {
		t.Helper()
		_, status := svc.GetISRCStatus(ctx, nil)
		_, start := svc.StartISRCLookup(ctx, nil)
		_, pause := svc.PauseISRCLookup(ctx, nil)
		_, plan := svc.PreviewISRCMerge(ctx, &yourspotifyv1.PreviewISRCMergeRequest{})
		_, usage := svc.GetSpotifyUsage(ctx, nil)
		_, instance := svc.GetInstanceStatus(ctx, nil)
		_, update := svc.GetUpdateStatus(ctx, nil)
		check(want, status, start, pause, plan, apply(true), usage, instance, update)
	}
	checkBoundary(connect.CodeUnauthenticated)
	signedIn = true
	_, start := svc.StartISRCLookup(ctx, nil)
	check(connect.CodeFailedPrecondition, start, apply(false))
	_, limit := svc.PreviewISRCMerge(ctx, &yourspotifyv1.PreviewISRCMergeRequest{Limit: 51})
	check(connect.CodeInvalidArgument, limit)
	must(t, apply(true))
	check(connect.CodeFailedPrecondition, apply(true))
	status, err := svc.GetISRCStatus(ctx, nil)
	must(t, err)
	if !status.Applying || status.LookupAvailable {
		t.Fatalf("expected apply queued without Spotify enabled: %v", status)
	}
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		return tx.SetUserAdmin(ctx, storedb.SetUserAdminParams{ID: user.ID, Admin: false})
	}))
	checkBoundary(connect.CodePermissionDenied)
}

func TestSpotifyUsageUsesPersistedWindowAndLatestEvents(t *testing.T) {
	db := testStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 8, 2, 15, 0, 0, time.UTC)
	hour := now.Truncate(time.Hour)
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		add := func(at time.Time, dimension, label string, count int64) {
			t.Helper()
			must(t, tx.AddSpotifyUsage(ctx, storedb.AddSpotifyUsageParams{HourMS: at.UnixMilli(), Dimension: dimension, Label: label, Count: count}))
		}
		add(hour, "source", "polling", 4)
		add(hour.Add(-time.Hour), "source", "import", 6)
		add(hour.Add(-time.Hour), "outcome", "retried429", 3)
		add(hour.Add(-24*time.Hour), "source", "isrc", 20)
		add(hour.Add(-25*time.Hour), "source", "extra", 9)
		add(hour.Add(-92*day), "source", "polling", 100)
		add(hour.Add(time.Hour), "source", "polling", 100)
		for i := range 53 {
			at := now.Add(time.Duration(i-51) * time.Second)
			_, err := tx.CreateSpotifyLimitEvent(ctx, storedb.CreateSpotifyLimitEventParams{
				Kind: "retried", Source: "polling", StartedAtMS: at.UnixMilli(), LastAtMS: at.UnixMilli(),
				Count: 1, MetadataJSON: `{}`,
			})
			must(t, err)
		}
		for at, count := range map[time.Time]int{
			now.Add(-65 * time.Minute): 5, now.Add(-55 * time.Minute): 3, now.Add(-5 * time.Minute): 6,
		} {
			for range count {
				must(t, tx.RecordSpotifyRecentRequest(ctx, at.UnixMilli()))
			}
		}
		must(t, tx.PutSpotifyHourlyBudget(ctx, 8))
		return tx.PutSpotifyBlock(ctx, storedb.PutSpotifyBlockParams{Kind: "ban", UntilMS: now.Add(time.Hour).UnixMilli()})
	}))
	res := &yourspotifyv1.GetSpotifyUsageResponse{}
	must(t, db.ReadStats(ctx, func(q *storedb.Queries) error { return readUsage(ctx, q, now, res) }))
	if len(res.Hourly) != 24 || len(res.Daily) != 30 || len(res.Weekly) != 13 {
		t.Fatalf("chart sizes: %d hourly, %d daily, %d weekly", len(res.Hourly), len(res.Daily), len(res.Weekly))
	}
	if res.LastDay.Requests != 10 || res.LastDay.PreviousRequests != 29 || res.LastFullHour.RateLimited != 3 || res.LastWeek.Requests != 39 {
		t.Fatalf("rolling windows: %v %v %v", res.LastFullHour, res.LastDay, res.LastWeek)
	}
	if res.Budget.Used != 30 || res.Budget.Background != 26 || res.Sources[len(res.Sources)-1].Requests != 9 {
		t.Fatalf("budget or sources: %v %v", res.Budget, res.Sources)
	}
	// The rolling hour counts the buckets from 01:15 on. The local pause ends
	// when the 01:20 bucket leaves it and 6 attempts remain.
	if res.Budget.HourlyLimit != 8 || res.Budget.HourlyUsed != 9 || res.Budget.PausedBy != "hourly" ||
		!res.Budget.ResumesAt.AsTime().Equal(hour.Add(25*time.Minute)) {
		t.Fatalf("hourly budget: %v", res.Budget)
	}
	if res.Block == nil || res.Block.Kind != "ban" || len(res.Limits) != 50 || !res.Limits[0].StartedAt.AsTime().Equal(now) {
		t.Fatalf("block or limits: %v, %d events", res.Block, len(res.Limits))
	}
}

func TestInstanceStatusCountsEveryAccount(t *testing.T) {
	db := testStore(t)
	ctx := t.Context()
	var admin int64
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		var users [2]int64
		for i, name := range []string{"fixture-admin", "fixture-member"} {
			user, err := tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: name, Admin: i == 0})
			if err != nil {
				return err
			}
			users[i] = user.ID
		}
		admin = users[0]
		artist, err := tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: "fixture-artist"})
		if err != nil {
			return err
		}
		track, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "fixture-track"})
		if err != nil {
			return err
		}
		for i, user := range []int64{users[0], users[1], users[1]} {
			_, err := tx.InsertListen(ctx, storage.ListenInput{
				UserID: user, OriginalTrackID: track.ID, PrimaryArtistID: sql.NullInt64{Int64: artist.ID, Valid: true},
				ArtistIDs: []int64{artist.ID}, PlayedAt: time.Date(2026, 12, 8, i, 0, 0, 0, time.UTC),
			})
			if err != nil {
				return err
			}
		}
		for _, status := range []string{"queued", "queued", "success"} {
			if _, err := tx.CreateImportJob(ctx, storedb.CreateImportJobParams{
				UserID: users[1], Kind: "history", Status: status, MetadataJSON: "{}",
			}); err != nil {
				return err
			}
		}
		return tx.PutMusicBrainzEnrichmentGenres(ctx, storedb.PutMusicBrainzEnrichmentGenresParams{
			ArtistID: artist.ID, SpotifyID: "fixture-artist", GenresJSON: `["rock"]`,
		})
	}))
	svc := New(db, enrichment.New(db, nil, nil, nil, nil), nil, func(context.Context) (int64, error) { return admin, nil }, nil)
	res, err := svc.GetInstanceStatus(ctx, nil)
	must(t, err)
	if res.Listens != 3 || res.Artists != 1 || res.MusicbrainzChecked != 1 || res.MusicbrainzEnabled || res.DatabaseBytes == 0 {
		t.Fatalf("instance counts: %v", res)
	}
	if len(res.Imports) != 2 || res.Imports[0].Status != "queued" || res.Imports[0].Count != 2 ||
		res.Imports[1].Status != "success" || res.Imports[1].Count != 1 {
		t.Fatalf("import counts: %v", res.Imports)
	}
	enabled := New(db, enrichment.New(db, nil, enrichment.NewMusicBrainzClient(nil, "fixture"), nil, nil), nil,
		func(context.Context) (int64, error) { return admin, nil }, nil)
	if res, err := enabled.GetInstanceStatus(ctx, nil); err != nil || !res.MusicbrainzEnabled {
		t.Fatalf("MusicBrainz enabled: %v, %v", res, err)
	}
}

func TestUpdateStatusReportsLatestRelease(t *testing.T) {
	db := testStore(t)
	ctx := t.Context()
	var admin int64
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		user, err := tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "fixture-admin", Admin: true})
		admin = user.ID
		return err
	}))
	requireAdmin := func(context.Context) (int64, error) { return admin, nil }
	jobs := enrichment.New(db, nil, nil, nil, nil)
	off, err := New(db, jobs, nil, requireAdmin, nil).GetUpdateStatus(ctx, nil)
	must(t, err)
	if off.Enabled || off.LatestVersion != "" {
		t.Fatalf("update checks turned off: %v", off)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"2.2.0","html_url":"https://github.com/Kirari04/your_spotify/releases/tag/2.2.0","published_at":"2026-12-01T10:00:00Z"}`))
	}))
	defer server.Close()
	checker := updatecheck.New(server.Client(), server.URL, nil)
	svc := New(db, jobs, checker, requireAdmin, nil)
	pending, err := svc.GetUpdateStatus(ctx, nil)
	must(t, err)
	if !pending.Enabled || pending.LatestVersion != "" || pending.CheckedAt != nil {
		t.Fatalf("before the first check: %v", pending)
	}
	must(t, checker.Check(ctx))
	res, err := svc.GetUpdateStatus(ctx, nil)
	must(t, err)
	if res.LatestVersion != "2.2.0" || res.ReleaseUrl == "" || res.CheckedAt == nil || res.FailedAt != nil ||
		!res.PublishedAt.AsTime().Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("after a check: %v", res)
	}
}

func testStore(t *testing.T) *storage.Store {
	t.Helper()
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "fixture.sqlite"))
	must(t, err)
	t.Cleanup(func() { must(t, db.Close()) })
	return db
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
