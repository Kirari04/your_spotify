package migrationdb

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/enrichment"
	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type offlineISRC struct{ t *testing.T }

func (c offlineISRC) LookupISRC(context.Context, string, string, time.Duration) (string, error) {
	c.t.Error("migration fixture attempted an ISRC lookup")
	return "", errors.New("offline migration fixture")
}

func TestHanutaEnrichmentCutover(t *testing.T) {
	ctx := t.Context()
	f := sourceFixture(t, mongomigrate.Hanuta)
	at := time.Date(2025, 6, 9, 12, 0, 0, 0, time.UTC)
	until := at.Add(time.Hour)
	for i, name := range []string{"pending", "known-miss", "unchecked"} {
		f.add(t, mongomigrate.Tracks, 40+i, bson.M{"id": name, "name": name, "duration_ms": 180000})
	}
	f.add(t, mongomigrate.ISRCLookups, 43, bson.M{"trackId": "pending", "isrc": "us-xy z-00-00001", "fetchedAt": at})
	f.add(t, mongomigrate.ISRCLookups, 44, bson.M{"trackId": "known-miss", "isrc": nil, "fetchedAt": at})
	f.add(t, mongomigrate.ISRCLookups, 45, bson.M{"trackId": "missing-track", "isrc": "USXYZ0000002", "fetchedAt": at})
	f.add(t, mongomigrate.ISRCLookups, 46, bson.M{"trackId": "known-miss", "isrc": "USXYZ0000003", "fetchedAt": at.Add(-time.Hour)})
	f.add(t, mongomigrate.ISRCMergeJobs, 47, bson.M{
		"startedBy": objectID(1), "slowdownMs": 2133.25, "budgetWait": true, "rateLimitedUntil": until, "applying": true,
		"lastApply": bson.M{"at": at, "tracksMerged": 5, "listensRepointed": 17},
	})
	f.add(t, mongomigrate.ISRCMergeJobs, 48, bson.M{"startedBy": objectID(99), "stoppedReason": "unknown"})
	f.add(t, mongomigrate.ISRCMergeJobs, 49, bson.M{"startedBy": objectID(2), "key": "other"})
	f.add(t, mongomigrate.Artists, 50, bson.M{"id": "both-genres", "genres": bson.A{"rock"}, "mbGenres": bson.A{"jazz"}, "mbGenresFetchedAt": at})
	f.add(t, mongomigrate.Artists, 51, bson.M{"id": "no-genres", "mbGenresFetchedAt": at})
	db, sink := openSink(t, filepath.Join(t.TempDir(), "migration.sqlite"), Options{})
	report, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{BatchRows: 1})
	if err != nil || !report.Validated {
		t.Fatalf("migration was not validated: %v", err)
	}
	issueIDs := make(map[mongomigrate.IssueCode][]mongomigrate.SourceID)
	err = sink.VisitIssues(ctx, func(code mongomigrate.IssueCode, issue mongomigrate.Issue) error {
		issueIDs[code] = append(issueIDs[code], issue.SourceID)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for code, ids := range map[mongomigrate.IssueCode][]int{
		"unresolved-isrc-lookup-track": {45}, "superseded-isrc-lookup": {46},
		"superseded-isrc-merge-job": {32}, "interrupted-isrc-merge-apply": {32, 47},
		"invalid-isrc-merge-job": {48, 49}, "unresolved-merge-job-owner": {48}, "merge-job-owner-not-admin": {49},
	} {
		var want []mongomigrate.SourceID
		for _, id := range ids {
			want = append(want, mongomigrate.SourceID(objectID(id).Hex()))
		}
		if got := issueIDs[code]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s issues = %v, want %v", code, got, want)
		}
	}
	retained, err := decodeDetails[mergeJobDetails](lookupMapping(t, db, mongomigrate.ISRCMergeJobs, 47))
	if err != nil || retained.Job.SlowdownMS == nil || *retained.Job.SlowdownMS != 2133.25 || !retained.Job.Applying {
		t.Fatalf("original merge job = %+v, %v", retained.Job, err)
	}
	lookup, err := decodeDetails[mongomigrate.ISRCLookup](lookupMapping(t, db, mongomigrate.ISRCLookups, 43))
	if err != nil || lookup.ISRC == nil || *lookup.ISRC != "us-xy z-00-00001" {
		t.Fatalf("original lookup = %+v, %v", lookup, err)
	}
	q := db.Read()
	unchecked, err := q.ListISRCEnrichmentUncheckedTracks(ctx, storedb.ListISRCEnrichmentUncheckedTracksParams{
		NowMS: key(until.UnixMilli()), BatchSize: 10,
	})
	if err != nil || len(unchecked) != 1 || unchecked[0].SpotifyID != "unchecked" {
		t.Fatalf("unchecked tracks = %+v, %v", unchecked, err)
	}
	jobs := enrichment.New(db, offlineISRC{t}, nil, nil, nil)
	status, err := jobs.ISRCStatus(ctx)
	if err != nil || status.LookupState != "budget" || !status.RetryAt.Equal(until) || status.Slowdown != 2134*time.Millisecond ||
		status.Applying || !status.ApplyCompletedAt.Equal(at) || status.TracksMerged != 5 || status.ListensRepointed != 17 ||
		status.Found != 1 || status.None != 2 || status.Remaining != 1 {
		t.Fatalf("migrated workflow = %+v, %v", status, err)
	}
	plan, err := jobs.PreviewISRC(ctx, "", 10)
	if err != nil || plan.TracksToMerge != 1 || len(plan.Groups) != 1 || plan.Groups[0].ISRC != "USXYZ0000001" {
		t.Fatalf("migrated merge plan = %+v, %v", plan, err)
	}
	if err := jobs.PauseISRC(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := q.GetISRCEnrichmentJob(ctx)
	if err != nil || state.LookupState != "paused" || state.RetryAtMS.Valid {
		t.Fatalf("paused workflow = %+v, %v", state, err)
	}
	if err := jobs.StartISRC(ctx, "user-spotify"); err != nil {
		t.Fatal(err)
	}
	if err := jobs.ApplyISRC(ctx); err != nil {
		t.Fatal(err)
	}
	state, err = q.GetISRCEnrichmentJob(ctx)
	if err != nil || state.LookupState != "running" || !state.Applying || state.ApplyAfterISRC != "" {
		t.Fatalf("restarted workflow = %+v, %v", state, err)
	}
	for artist, want := range map[string][]string{"artist": {"jazz"}, "both-genres": {"rock"}, "no-genres": {}} {
		got, err := jobs.ArtistGenres(ctx, artist)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s genres = %v, want %v (%v)", artist, got, want, err)
		}
	}
	emptyRetry := at.Add(30 * 24 * time.Hour)
	for _, check := range []struct {
		at   time.Time
		want []string
	}{{emptyRetry.Add(-time.Millisecond), []string{"artist"}}, {emptyRetry, []string{"artist", "no-genres"}}} {
		rows, err := q.ListMusicBrainzEnrichmentArtists(ctx, storedb.ListMusicBrainzEnrichmentArtistsParams{NowMS: key(check.at.UnixMilli()), BatchSize: 10})
		var got []string
		for _, row := range rows {
			got = append(got, row.SpotifyID)
		}
		if err != nil || !reflect.DeepEqual(got, check.want) {
			t.Errorf("MusicBrainz artists due at %s = %v, want %v (%v)", check.at, got, check.want, err)
		}
	}
}

func TestLegacyISRCState(t *testing.T) {
	until := time.Date(2025, 6, 9, 12, 0, 0, 0, time.UTC)
	admin := key(1)
	for _, test := range []struct {
		name        string
		reason      string
		admin       sql.NullInt64
		until       *time.Time
		budget      bool
		wantState   string
		wantRetryAt sql.NullInt64
	}{
		{name: "running", admin: admin, wantState: "running"},
		{name: "not-started", reason: "not-started", admin: admin, wantState: "not-started"},
		{name: "paused wait", reason: "paused", admin: admin, until: &until, budget: true, wantState: "paused"},
		{name: "reauth", reason: "reauth", admin: admin, wantState: "reauth"},
		{name: "missing", reason: "user-missing", wantState: "user-missing"},
		{name: "unresolved active admin", until: &until, wantState: "user-missing"},
		{name: "ban with resume margin", admin: admin, until: &until, wantState: "rate-limited", wantRetryAt: key(until.Add(5 * time.Minute).UnixMilli())},
		{name: "budget without deadline", admin: admin, budget: true, wantState: "budget"},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := &mongomigrate.ISRCMergeJob{Key: "job", StoppedReason: &test.reason, RateLimitedUntil: test.until, BudgetWait: test.budget}
			got, valid := isrcJobState(row, test.admin)
			if !valid || got.LookupState != test.wantState || got.RetryAtMS != test.wantRetryAt || got.SlowdownMS != 3000 {
				t.Fatalf("projected workflow = %+v, valid %t", got, valid)
			}
		})
	}
	for _, test := range []struct {
		slowdown float64
		want     int64
	}{{0, 0}, {0.25, 1}, {31999.5, 32000}, {1e50, 32000}} {
		got, valid := isrcJobState(&mongomigrate.ISRCMergeJob{Key: "job", SlowdownMS: &test.slowdown}, admin)
		if !valid || got.SlowdownMS != test.want {
			t.Errorf("slowdown for %v = %d, want %d", test.slowdown, got.SlowdownMS, test.want)
		}
	}
}

func TestEnrichmentReadbackRejectsChangedLookupAndReplayRepairsIt(t *testing.T) {
	ctx := t.Context()
	f := sourceFixture(t, mongomigrate.Hanuta)
	path := filepath.Join(t.TempDir(), "migration.sqlite")
	db, sink := openSink(t, path, Options{})
	wrapped := beforeReadback{Sink: sink, change: func() error {
		conn, err := sql.Open("sqlite", path)
		if err != nil {
			return err
		}
		defer conn.Close()
		_, err = conn.ExecContext(ctx, "UPDATE isrc_enrichment_lookups SET fetched_at_ms = fetched_at_ms + 1")
		return err
	}}
	if report, err := mongomigrate.Run(ctx, f, wrapped, mongomigrate.Options{}); err == nil || report.Validated {
		t.Fatalf("validation passed after a lookup changed: %v", err)
	}
	if err := CheckReady(ctx, db); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("readiness after failed validation: %v", err)
	}
	if report, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{}); err != nil || !report.Validated {
		t.Fatalf("replay did not repair the lookup: %v", err)
	}
}
