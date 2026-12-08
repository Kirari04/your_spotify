package enrichment

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type lookupFunc func(context.Context, string, string, time.Duration) (string, error)

func (f lookupFunc) LookupISRC(ctx context.Context, userID, trackID string, slowdown time.Duration) (string, error) {
	return f(ctx, userID, trackID, slowdown)
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func testStore(t *testing.T) (*storage.Store, int64) {
	t.Helper()
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "test.sqlite"))
	must(t, err)
	t.Cleanup(func() { must(t, db.Close()) })
	var admin storedb.User
	must(t, db.Write(t.Context(), func(tx *storage.Tx) error {
		admin, err = tx.CreateUser(t.Context(), storedb.CreateUserParams{SpotifyID: "admin", Admin: true})
		return err
	}))
	return db, admin.ID
}

func addTrack(t *testing.T, db *storage.Store, spotifyID, isrc, metadata string) int64 {
	t.Helper()
	var track storedb.Track
	must(t, db.Write(t.Context(), func(tx *storage.Tx) (err error) {
		track, err = tx.UpsertTrack(t.Context(), storedb.UpsertTrackParams{
			SpotifyID: spotifyID, Name: spotifyID, DurationMS: 123000, MetadataJSON: metadata,
			ISRC: sql.NullString{String: isrc, Valid: isrc != ""},
		})
		return err
	}))
	return track.ID
}

func TestISRCPreviewAndResumableApplyPreservePlayback(t *testing.T) {
	db, user := testStore(t)
	ctx := t.Context()
	aliasRoot := addTrack(t, db, "old", "USXXX1234567", "{}")
	alias := addTrack(t, db, "alias", "", "{}")
	primary := addTrack(t, db, "new", "", `{"keep":42}`)
	addTrack(t, db, "single", "", "{}")
	addTrack(t, db, "missing", "", "{}")
	addTrack(t, db, "checked", "", `{"spotify_catalog_checked":true}`)

	var original storedb.Listen
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		if err := tx.MergeTracks(ctx, alias, aliasRoot); err != nil {
			return err
		}
		artist, err := tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: "guest"})
		if err != nil {
			return err
		}
		album, err := tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{SpotifyID: "live"})
		if err != nil {
			return err
		}
		id, err := tx.InsertListen(ctx, storage.ListenInput{
			UserID: user, OriginalTrackID: alias, AlbumID: sql.NullInt64{Int64: album.ID, Valid: true},
			PrimaryArtistID: sql.NullInt64{Int64: artist.ID, Valid: true}, ArtistIDs: []int64{artist.ID},
			PlayedAt: time.UnixMilli(12345), DurationMS: 345678, Removed: true,
		})
		if err != nil {
			return err
		}
		original, err = tx.GetListen(ctx, storedb.GetListenParams{ID: id, UserID: user})
		if err != nil {
			return err
		}
		for i := range 2 {
			_, err := tx.InsertListen(ctx, storage.ListenInput{
				UserID: user, OriginalTrackID: primary, PlayedAt: time.UnixMilli(int64(i)),
			})
			if err != nil {
				return err
			}
		}
		return nil
	}))

	calls := []string{}
	client := lookupFunc(func(ctx context.Context, owner, track string, slowdown time.Duration) (string, error) {
		calls = append(calls, track)
		if owner != "admin" || slowdown != 3*time.Second {
			t.Fatalf("unexpected lookup owner or pacing %s %s", owner, slowdown)
		}
		// Taking the writer inside the fake network request would deadlock if
		// the job held the writer connection across remote I/O.
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		must(t, db.Write(ctx, func(*storage.Tx) error { return nil }))
		return map[string]string{"new": " us-xxx-1234567 ", "single": "ZZXXX1234567"}[track], nil
	})
	s := New(db, client, nil, nil, nil)
	must(t, s.StartISRC(ctx, "admin"))
	_, err := s.stepISRC(ctx)
	must(t, err)
	if !reflect.DeepEqual(calls, []string{"new", "single", "missing"}) {
		t.Fatalf("unexpected lookups %v", calls)
	}
	must(t, s.PauseISRC(ctx))
	status, err := s.ISRCStatus(ctx)
	must(t, err)
	if status.LookupState != "paused" || status.Checked != 3 || status.Found != 2 || status.None != 1 || status.Remaining != 0 {
		t.Fatalf("unexpected lookup status %+v", status)
	}

	first, err := s.PreviewISRC(ctx, "", 1)
	must(t, err)
	if len(first.Groups) != 1 || first.Groups[0].Primary.ID != "new" || first.Groups[0].Secondaries[0].ID != "old" ||
		first.TracksToMerge != 1 || first.ListensToRepoint != 1 || first.ISRCsToStore != 1 || first.NextISRC != "USXXX1234567" {
		t.Fatalf("unexpected first preview %+v", first)
	}
	next, err := s.PreviewISRC(ctx, first.NextISRC, 1)
	must(t, err)
	if len(next.Groups) != 0 || next.ISRCsToStore != 1 || next.NextISRC != "" {
		t.Fatalf("unexpected second preview %+v", next)
	}
	before, err := db.Read().GetTrack(ctx, primary)
	must(t, err)
	if before.ISRC.Valid {
		t.Fatalf("preview assigned ISRC: %+v", before)
	}

	must(t, s.ApplyISRC(ctx))
	if err := s.ApplyISRC(ctx); !errors.Is(err, ErrApplyInProgress) {
		t.Fatalf("duplicate apply returned %v", err)
	}
	_, err = s.stepISRC(ctx)
	must(t, err)
	// Simulate resuming from another process instance with no Spotify setup.
	s = New(db, nil, nil, nil, nil)
	_, err = s.stepISRC(ctx)
	must(t, err)
	_, err = s.stepISRC(ctx)
	must(t, err)
	status, err = s.ISRCStatus(ctx)
	must(t, err)
	if status.Applying || status.TracksMerged != 1 || status.ListensRepointed != 1 || status.ISRCsStored != 2 || status.LookupState != "paused" {
		t.Fatalf("unexpected apply status %+v", status)
	}

	got, err := db.Read().GetListen(ctx, storedb.GetListenParams{ID: original.ID, UserID: user})
	must(t, err)
	original.TrackID = primary
	if got != original {
		t.Fatalf("listen after apply %+v, want %+v", got, original)
	}
	credits, err := db.Read().ListListenArtists(ctx, []int64{original.ID})
	must(t, err)
	if len(credits) != 1 || credits[0].SpotifyID != "guest" {
		t.Fatalf("playback credits changed: %+v", credits)
	}
	canonical, err := db.CanonicalTrackID(ctx, alias)
	must(t, err)
	if canonical != primary {
		t.Fatalf("alias resolved to %d, want %d", canonical, primary)
	}
	primaryAfter, err := db.Read().GetTrack(ctx, primary)
	must(t, err)
	if !primaryAfter.ISRC.Valid || primaryAfter.ISRC.String != first.NextISRC || primaryAfter.MetadataJSON != before.MetadataJSON {
		t.Fatalf("unexpected primary after apply %+v", primaryAfter)
	}
	final, err := s.PreviewISRC(ctx, "", 20)
	must(t, err)
	if len(final.Groups) != 0 || final.ISRCsToStore != 0 {
		t.Fatalf("apply left more work: %+v", final)
	}
}

func TestISRCUsesSharedSpotifyBudgetAndDurablePause(t *testing.T) {
	db, user := testStore(t)
	ctx := t.Context()
	addTrack(t, db, "first", "", "{}")
	addTrack(t, db, "second", "", "{}")
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
			UserID: user, AccessToken: sql.NullString{String: "fake", Valid: true},
			ExpiresAtMS: optionalTime(time.Now().Add(time.Hour)), TokenType: "Bearer",
		})
		return err
	}))
	requests := 0
	store := spotifydb.New(db)
	queue, err := spotify.NewQueue(ctx, store, transportFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.URL.Path != "/v1/tracks/first" {
			t.Errorf("unexpected Spotify request %s", req.URL.Path)
		}
		return response(http.StatusNotFound, `{}`), nil
	}), 0, nil)
	must(t, err)
	s := New(db, spotify.NewClient(queue, store, spotify.OAuthConfig{}), nil, nil, nil)
	must(t, s.StartISRC(ctx, "admin"))
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		err := tx.PutInstanceSettings(ctx, storedb.PutInstanceSettingsParams{SpotifyDailyBudget: 1})
		if err != nil {
			return err
		}
		job, err := tx.GetISRCEnrichmentJob(ctx)
		if err != nil {
			return err
		}
		return tx.SetISRCEnrichmentLookupState(ctx, storedb.SetISRCEnrichmentLookupStateParams{
			LookupState: job.LookupState, ExpectedRevision: job.LookupRevision,
		})
	}))
	_, err = s.stepISRC(ctx)
	must(t, err)
	must(t, queue.Drain(ctx))
	status, err := s.ISRCStatus(ctx)
	must(t, err)
	if requests != 1 || status.LookupState != "budget" || status.RetryAt.IsZero() || status.None != 1 || status.Remaining != 1 {
		t.Fatalf("budget did not pause before a second request: calls=%d status=%+v", requests, status)
	}
	hour := time.Now().UTC().Truncate(time.Hour).UnixMilli()
	usage, err := db.Read().ListSpotifyUsage(ctx, storedb.ListSpotifyUsageParams{FirstHourMS: hour, EndHourMS: hour + time.Hour.Milliseconds()})
	must(t, err)
	for _, entry := range usage {
		if entry.Dimension == "source" && entry.Label == string(spotify.SourceISRC) && entry.Count == 1 {
			return
		}
	}
	t.Fatalf("Spotify attempt was not attributed to the ISRC source: %+v", usage)
}

func TestPauseISRCInterruptsLookup(t *testing.T) {
	db, _ := testStore(t)
	addTrack(t, db, "one", "", "{}")
	started := make(chan struct{})
	client := lookupFunc(func(ctx context.Context, _, _ string, _ time.Duration) (string, error) {
		close(started)
		<-ctx.Done()
		return "USXXX1234567", nil
	})
	s := New(db, client, nil, nil, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	must(t, s.StartISRC(ctx, "admin"))
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	must(t, s.PauseISRC(ctx))
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	status, err := s.ISRCStatus(t.Context())
	must(t, err)
	if status.Checked != 0 || status.LookupState != "paused" {
		t.Fatalf("cancelled lookup persisted: %+v", status)
	}
}

func TestMusicBrainzBatchPacesAndKeepsSpotifyMetadata(t *testing.T) {
	db, _ := testStore(t)
	ctx := t.Context()
	upsert := func(metadata string) {
		must(t, db.Write(ctx, func(tx *storage.Tx) error {
			_, err := tx.UpsertArtist(ctx, storedb.UpsertArtistParams{
				SpotifyID: "artist", Name: "Artist", MetadataJSON: metadata,
			})
			return err
		}))
	}
	upsert(`{"genres":["spotify"],"popularity":33}`)
	var calls []time.Time
	client := NewMusicBrainzClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, time.Now())
		// Still reachable while MusicBrainz is in flight.
		lockCtx, cancel := context.WithTimeout(req.Context(), time.Second)
		defer cancel()
		must(t, db.Write(lockCtx, func(*storage.Tx) error { return nil }))
		if req.Header.Get("User-Agent") != "YourSpotify/test" || req.URL.Host != "musicbrainz.org" {
			t.Fatalf("unexpected MusicBrainz request: %v", req)
		}
		switch req.URL.Path {
		case "/ws/2/url":
			if got := req.URL.Query().Get("resource"); got != "https://open.spotify.com/artist/artist" {
				t.Fatalf("looked up MusicBrainz resource %q", got)
			}
			return response(http.StatusOK, `{"relations":[{"artist":{"id":"a1"}}]}`), nil
		case "/ws/2/artist/a1":
			return response(http.StatusOK, `{"genres":[{"name":" Jazz ","count":2},{"name":"Ambient","count":4},{"name":"Unused","count":0}]}`), nil
		default:
			return nil, fmt.Errorf("unexpected MusicBrainz path %s", req.URL.Path)
		}
	})}, "YourSpotify/test")
	client.interval = 10 * time.Millisecond
	s := New(db, nil, client, nil, nil)
	count, err := s.enrichMusicBrainzBatch(ctx)
	must(t, err)
	if count != 1 || len(calls) != 2 || calls[1].Sub(calls[0]) < client.interval-time.Millisecond {
		t.Fatalf("incorrect MusicBrainz scheduling: %d %v", count, calls)
	}
	genres, err := s.ArtistGenres(ctx, "artist")
	must(t, err)
	if !reflect.DeepEqual(genres, []string{"spotify"}) {
		t.Fatalf("expected Spotify genres, got %v", genres)
	}
	artist, err := db.Read().GetArtistBySpotifyID(ctx, "artist")
	must(t, err)
	if artist.MetadataJSON != `{"genres":["spotify"],"popularity":33}` {
		t.Fatalf("MusicBrainz altered Spotify metadata: %+v", artist)
	}
	upsert(`{"genres":[],"popularity":42}`)
	genres, err = s.ArtistGenres(ctx, "artist")
	must(t, err)
	if !reflect.DeepEqual(genres, []string{"ambient", "jazz"}) {
		t.Fatalf("expected MusicBrainz genres after Spotify refresh, got %v", genres)
	}
	count, err = s.enrichMusicBrainzBatch(ctx)
	must(t, err)
	if count != 0 || len(calls) != 2 {
		t.Fatalf("successful MusicBrainz work repeated: %d %v", count, calls)
	}
}

func TestISRCRateLimitRestoresWait(t *testing.T) {
	db, _ := testStore(t)
	ctx := t.Context()
	addTrack(t, db, "blocked", "", "{}")
	until := time.Now().Add(time.Hour).Truncate(time.Millisecond)
	client := lookupFunc(func(context.Context, string, string, time.Duration) (string, error) {
		return "", &spotify.RateLimitedError{Until: until, Kind: spotify.OutcomeBan}
	})
	s := New(db, client, nil, nil, nil)
	must(t, s.StartISRC(ctx, "admin"))
	_, err := s.stepISRC(ctx)
	must(t, err)
	s = New(db, lookupFunc(func(context.Context, string, string, time.Duration) (string, error) {
		t.Fatal("sent a request during durable rate-limit wait")
		return "", nil
	}), nil, nil, nil)
	delay, err := s.stepISRC(ctx)
	must(t, err)
	status, err := s.ISRCStatus(ctx)
	must(t, err)
	if delay <= time.Hour || status.LookupState != "rate-limited" || status.Slowdown != 4500*time.Millisecond ||
		!status.RetryAt.Equal(until.Add(spotify.ResumeMargin)) || status.Checked != 0 {
		t.Fatalf("unexpected restored rate limit: %s %+v", delay, status)
	}
}

func TestISRCApplyBoundsWorkAndResumesSameCode(t *testing.T) {
	db, _ := testStore(t)
	ctx := t.Context()
	const code = "USXXX1234567"
	primary := addTrack(t, db, "oldest", code, "{}")
	for i := range mergeBatch + 2 {
		addTrack(t, db, fmt.Sprintf("new-%d", i), code, "{}")
	}
	s := New(db, nil, nil, nil, nil)
	must(t, s.ApplyISRC(ctx))
	_, err := s.stepISRC(ctx)
	must(t, err)
	partial, err := s.ISRCStatus(ctx)
	must(t, err)
	if !partial.Applying || partial.TracksMerged != mergeBatch {
		t.Fatalf("incorrect apply batch size: %+v", partial)
	}
	s = New(db, nil, nil, nil, nil)
	_, err = s.stepISRC(ctx)
	must(t, err)
	_, err = s.stepISRC(ctx)
	must(t, err)
	full, err := s.ISRCStatus(ctx)
	must(t, err)
	if full.Applying || full.TracksMerged != mergeBatch+2 {
		t.Fatalf("apply skipped remaining tracks: %+v", full)
	}
	last, err := db.Read().GetTrackBySpotifyID(ctx, fmt.Sprintf("new-%d", mergeBatch+1))
	must(t, err)
	if !last.MergedInto.Valid || last.MergedInto.Int64 != primary {
		t.Fatalf("wrong canonical tie-break: %+v", last)
	}
}

func TestMusicBrainzCancellationLeavesArtistEligible(t *testing.T) {
	db, _ := testStore(t)
	must(t, db.Write(t.Context(), func(tx *storage.Tx) error {
		_, err := tx.UpsertArtist(t.Context(), storedb.UpsertArtistParams{SpotifyID: "artist"})
		return err
	}))
	started := make(chan struct{})
	client := NewMusicBrainzClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		close(started)
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}, "")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	results := make(chan error, 1)
	s := New(db, nil, client, nil, nil)
	go func() { results <- s.Run(ctx) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	if err := <-results; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	artists, err := db.Read().ListMusicBrainzEnrichmentArtists(t.Context(), storedb.ListMusicBrainzEnrichmentArtistsParams{
		NowMS: optionalTime(time.Now()), BatchSize: 1,
	})
	must(t, err)
	if len(artists) != 1 || artists[0].SpotifyID != "artist" {
		t.Fatalf("cancelled MusicBrainz request consumed artist: %+v", artists)
	}
}

// A budget pause holds the lookup until its retry time unless the allowance
// that paused it has resume room, as import jobs do.
func TestISRCBudgetPauseHonorsRetryTime(t *testing.T) {
	ctx := t.Context()
	db, _ := testStore(t)
	addTrack(t, db, "first", "", "{}")
	calls := 0
	s := New(db, lookupFunc(func(context.Context, string, string, time.Duration) (string, error) {
		calls++
		return "USXXX1234567", nil
	}), nil, nil, nil)
	must(t, s.StartISRC(ctx, "admin"))

	now := time.Now().UTC()
	pause := func(window string, used int64) {
		t.Helper()
		must(t, db.Write(ctx, func(tx *storage.Tx) error {
			later := now.Add(48 * time.Hour).UnixMilli()
			if _, err := tx.DeleteSpotifyRecentRequestsBefore(ctx, later); err != nil {
				return err
			}
			if _, err := tx.DeleteSpotifyUsageBefore(ctx, later); err != nil {
				return err
			}
			if err := tx.PutMongoRecentRequests(ctx, storedb.PutMongoRecentRequestsParams{
				BucketMS: now.Truncate(spotify.RecentBucketSize).UnixMilli(), Count: used,
			}); err != nil {
				return err
			}
			if err := tx.AddSpotifyUsage(ctx, storedb.AddSpotifyUsageParams{
				HourMS: now.Truncate(time.Hour).UnixMilli(), Dimension: "source", Label: "isrc", Count: used,
			}); err != nil {
				return err
			}
			job, err := tx.GetISRCEnrichmentJob(ctx)
			if err != nil {
				return err
			}
			return tx.SetISRCEnrichmentBudgetPause(ctx, storedb.SetISRCEnrichmentBudgetPauseParams{
				RetryAtMS: optionalTime(now.Add(30 * time.Minute)), BudgetWindow: window, ExpectedRevision: job.LookupRevision,
			})
		}))
	}
	limits := func(daily, hourly int64) {
		t.Helper()
		must(t, db.Write(ctx, func(tx *storage.Tx) error {
			if err := tx.PutInstanceSettings(ctx, storedb.PutInstanceSettingsParams{
				AllowRegistrations: true, AllowAffinity: true, SpotifyDailyBudget: daily,
			}); err != nil {
				return err
			}
			return tx.PutSpotifyHourlyBudget(ctx, hourly)
		}))
	}
	step := func(name string, wantCalls int) {
		t.Helper()
		delay, err := s.stepISRC(ctx)
		must(t, err)
		if calls != wantCalls {
			t.Fatalf("%s: %d lookups, want %d", name, calls, wantCalls)
		}
		if wantCalls == 0 && (delay <= 0 || delay > budgetRecheckInterval) {
			t.Fatalf("%s: recheck in %v", name, delay)
		}
	}

	// One request left the rolling hour, but the resume room is five.
	limits(4500, 50)
	pause("hourly", 49)
	step("one free request", 0)
	pause("hourly", 46)
	step("partial expiry", 0)

	// A pause recorded without its window needs room in both limits, so a
	// raised hourly limit does not end it while the daily window is nearly full.
	limits(500, 50)
	pause("", 450)
	limits(500, 1000)
	step("older daily pause with raised hourly limit", 0)

	// Raising the hourly limit ends an hourly pause although the daily
	// window, which did not pause it, is inside its resume room: 49 of 60.
	limits(500, 50)
	pause("hourly", 49)
	limits(60, 1000)
	step("raised hourly limit", 1)
}
