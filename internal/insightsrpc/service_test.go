package insightsrpc

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const catalogFixture = `
INSERT INTO users (id, spotify_id, display_name) VALUES (1,'owner','Owner'),(2,'peer','Peer'),(3,'empty','Empty');
INSERT INTO user_settings (user_id, metric_used, timezone, week_starts_on) VALUES
  (1,'duration','America/New_York',0),(2,'number','UTC',1),(3,'number','Not/AZone',1);
INSERT INTO artists (id, spotify_id, name, metadata_json) VALUES
  (1,'known','Known','{"genres":["rock","pop"]}'),(2,'find','Find','{"genres":["jazz"]}'),(3,'secret','Secret','{"genres":["hidden"]}');
INSERT INTO albums (id, spotify_id, name, cover_url, metadata_json) VALUES
  (1,'first-release','First','cover-one','{"release_date":"1999","album_type":"album"}'),
  (2,'new-release','New','cover-two','{"release_date":"2025","album_type":"single"}');
INSERT INTO tracks (id, spotify_id, name, album_id, duration_ms, metadata_json) VALUES
  (1,'old','Old',1,200000,'{}'),(2,'new','New',1,100000,'{"explicit":true}'),(3,'secret','Secret',2,300000,'{}'),
  (4,'familiar','Familiar',2,200000,'{}');
INSERT INTO track_artists (track_id, position, artist_id) VALUES (1,0,1),(2,0,2),(3,0,3),(4,0,1);
`

type testFixture struct {
	db  *sql.DB
	svc *Service
}

func fixture(t testing.TB) testFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "insights.sqlite")
	store, err := storage.Open(t.Context(), path)
	must(t, err)
	t.Cleanup(func() { _ = store.Close() })
	db, err := sql.Open("sqlite", path)
	must(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(t.Context(), catalogFixture)
	must(t, err)
	svc := New(store, func(context.Context) (int64, error) { return 1, nil }, time.UTC, nil)
	svc.now = func() time.Time { return at(t, "2026-02-13T04:30:00Z") }
	return testFixture{db, svc}
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func at(t testing.TB, raw string) time.Time {
	t.Helper()
	date, err := time.Parse(time.RFC3339Nano, raw)
	must(t, err)
	return date
}

func (f testFixture) play(t *testing.T, owner, track, album, artist int, date time.Time, duration int, removed, blacklisted, hidden bool) {
	t.Helper()
	_, err := f.db.ExecContext(t.Context(), `
INSERT INTO listens (user_id, track_id, original_track_id, album_id, primary_artist_id, played_at_ms,
                     duration_ms, removed, artist_blacklisted, legacy_hidden)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, owner, track, track, album, artist, date.UnixMilli(), duration, removed, blacklisted, hidden)
	must(t, err)
}

func TestInsightViewsHonorOwnerVisibilityAndPeriods(t *testing.T) {
	f := fixture(t)
	ctx := t.Context()
	historic := at(t, "2024-02-13T04:00:00Z")
	for i := range 12 {
		f.play(t, 1, 1, 1, 1, historic.Add(-24*time.Hour*time.Duration(i)), 20_000, false, false, false)
	}
	pStart := at(t, "2025-02-13T04:00:00Z")
	pEnd := pStart.Add(2 * time.Hour)
	p := &v1.ListeningPeriod{Start: timestamppb.New(pStart), End: timestamppb.New(pEnd)}
	// Exact bounds establish history for discovery but do not count in the period.
	f.play(t, 1, 1, 1, 1, pStart, 20_000, false, false, false)
	f.play(t, 1, 1, 1, 1, pEnd, 20_000, false, false, false)
	f.play(t, 1, 2, 2, 2, pStart.Add(time.Minute), 60_000, false, false, false)
	f.play(t, 1, 4, 2, 1, pStart.Add(2*time.Minute), 40_000, false, false, false)
	// Retention uses later visible plays outside the selected period.
	f.play(t, 1, 2, 2, 2, pStart.AddDate(0, 4, 0), 60_000, false, false, false)
	f.play(t, 1, 2, 2, 2, pStart.AddDate(0, 4, 1), 60_000, false, false, false)
	f.play(t, 1, 2, 2, 2, pStart.AddDate(0, 4, 2), 60_000, false, false, false)
	f.play(t, 1, 3, 2, 3, pStart.Add(time.Second), 300_000, true, false, false)
	f.play(t, 1, 3, 2, 3, pStart.Add(2*time.Second), 300_000, false, true, false)
	f.play(t, 1, 3, 2, 3, pStart.Add(3*time.Second), 300_000, false, false, true)
	f.play(t, 2, 3, 2, 3, pStart.Add(4*time.Second), 300_000, false, false, false)

	story, err := f.svc.GetStory(ctx, &v1.GetStoryRequest{})
	must(t, err)
	if story.Timezone != "America/New_York" || story.FirstMonth != "2024-02" || story.LastMonth != "2025-06" ||
		len(story.ForgottenTracks) != 1 || story.ForgottenTracks[0].Item.Id != "old" || len(story.LoyalTracks) != 3 {
		t.Fatalf("story = %v", story)
	}
	anniversary, err := f.svc.GetOnThisDay(ctx, &v1.GetOnThisDayRequest{})
	must(t, err)
	if anniversary.Date != "2026-02-12" || len(anniversary.Anniversaries) != 2 ||
		anniversary.Anniversaries[0].Date != "2025-02-12" || anniversary.Anniversaries[0].Listens != 3 ||
		anniversary.Anniversaries[0].FavoriteTrack.Id != "old" {
		t.Fatalf("anniversaries = %v", anniversary)
	}
	habits, err := f.svc.GetHabits(ctx, &v1.GetHabitsRequest{Period: p})
	must(t, err)
	if habits.Overview.Total.Listens != 2 || habits.Usual.Total.Listens != 19 || habits.WeekStartsOn != 7 ||
		len(habits.DayParts) != 1 || habits.DayParts[0].Part != v1.DayPart_DAY_PART_NIGHT ||
		habits.DayParts[0].Artists[0].Id != "find" || habits.NewTracks != 2 || habits.NewArtists != 1 ||
		len(habits.Sessions) != 1 || habits.Sessions[0].ElapsedMs != 100_000 || habits.Sessions[0].Summary.Total.Listens != 2 {
		t.Fatalf("habits = %v", habits)
	}

	taste, err := f.svc.GetTaste(ctx, &v1.GetTasteRequest{Period: p})
	must(t, err)
	data := taste.Taste
	if data.ExplicitListens != 1 || data.CleanListens != 1 || data.FreshListens != 2 || data.GenreCoveredListens != 2 ||
		len(data.ReleaseYears) != 1 || data.ReleaseYears[0].Year != 2025 || data.ReleaseYears[0].TopTrack.Id != "familiar" ||
		data.LengthBucketListens[0] != 1 || data.LengthBucketListens[2] != 1 || len(data.Genres) != 3 {
		t.Fatalf("taste = %v", taste)
	}
	result, err := f.svc.GetDiscoveries(ctx, &v1.GetDiscoveriesRequest{Period: p})
	must(t, err)
	d := result.Discoveries
	if d.Listens != 2 || d.NewArtists != 1 || d.NewTracks != 2 || d.NewTracksByKnownArtists != 1 ||
		len(d.ArtistComebacks) != 0 || len(d.KeptTracks) != 1 || d.KeptTracks[0].Item.Id != "new" ||
		d.StuckArtists != 1 || d.StickingArtists[0].LaterListens != 3 || len(d.NewArtistsRanked) != 1 ||
		d.NewArtistsRanked[0].GetFirstTrack().GetId() != "new" || d.Steps[0].NewTrackListens != 2 {
		t.Fatalf("discoveries = %v", d)
	}

	recap, err := f.svc.GetRecap(ctx, &v1.GetRecapRequest{})
	must(t, err)
	if recap.Year != 2025 || recap.FirstYear != 2024 || recap.SoFar || recap.Current.Total.Listens != 7 ||
		recap.Previous.Total.Listens != 12 || len(recap.Months) != 2 || recap.Tracks[0].Item.Id != "new" ||
		recap.Tracks[0].PreviousRank != 0 || recap.Period.Start.AsTime() != at(t, "2025-01-01T05:00:00Z") {
		t.Fatalf("recap = %v", recap)
	}
}

func TestSessionPreviewCapsLargeSession(t *testing.T) {
	f := fixture(t)
	start := at(t, "2025-01-01T12:00:00Z")
	for i := range 77 {
		f.play(t, 1, 1, 1, 1, start.Add(time.Minute*time.Duration(i)), 60_000, false, false, false)
	}
	out, err := f.svc.GetHabits(t.Context(), &v1.GetHabitsRequest{})
	must(t, err)
	if len(out.Sessions) != 1 || out.Sessions[0].Summary.Total.Listens != 77 ||
		len(out.Sessions[0].Plays) != sessionPlayLimit || !out.Sessions[0].PlaysTruncated || out.Sessions[0].ElapsedMs != 77*60_000 {
		t.Fatalf("session preview did not preserve the exact totals: %v", out.Sessions)
	}
}

func TestAuthorizationAndInvalidFilters(t *testing.T) {
	f := fixture(t)
	ctx := t.Context()
	if _, err := f.svc.GetRecap(ctx, &v1.GetRecapRequest{Year: 2027}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid year: %v", err)
	}
	if _, err := f.svc.GetTaste(ctx, &v1.GetTasteRequest{Step: 999}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid step: %v", err)
	}
	if _, err := f.svc.GetHabits(ctx, &v1.GetHabitsRequest{Period: &v1.ListeningPeriod{Start: &timestamppb.Timestamp{Nanos: -1}}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid period: %v", err)
	}
	f.svc.requireUser = func(context.Context) (int64, error) { return 3, nil }
	out, err := f.svc.GetRecap(ctx, &v1.GetRecapRequest{})
	must(t, err)
	if out.Year != 2026 || !out.SoFar || out.Current.Timezone != "UTC" || out.Current.Total.Listens != 0 {
		t.Fatalf("empty recap = %v", out)
	}
	f.svc.requireUser = func(context.Context) (int64, error) { return 0, nil }
	if _, err := f.svc.GetStory(ctx, &v1.GetStoryRequest{}); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous story: %v", err)
	}
}

func TestInsightAdmissionKeepsHistoryReadable(t *testing.T) {
	f := fixture(t)
	f.play(t, 1, 1, 1, 1, at(t, "2025-01-02T03:00:00Z"), 45000, false, false, false)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	started := make(chan struct{}, 2)
	done := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := readInsight(ctx, f.svc, "fixture", nil, func(s snapshot) (*v1.GetStoryResponse, error) {
				started <- struct{}{}
				<-s.ctx.Done()
				return nil, s.ctx.Err()
			})
			done <- err
		}()
	}
	defer func() {
		cancel()
		for range 2 {
			if err := <-done; connect.CodeOf(err) != connect.CodeCanceled {
				t.Errorf("active Insights request returned %v after cancellation", err)
			}
		}
	}()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("two Insights reads did not start")
		}
	}
	pending, stop := context.WithTimeout(ctx, 30*time.Millisecond)
	defer stop()
	if _, err := f.svc.GetHabits(pending, &v1.GetHabitsRequest{}); connect.CodeOf(err) != connect.CodeDeadlineExceeded {
		t.Fatalf("queued Insights request returned %v", err)
	}
	history, err := f.svc.db.ListHistory(ctx, storage.HistoryQuery{UserID: 1})
	must(t, err)
	if len(history.Listens) != 1 {
		t.Fatalf("History returned %d listens during Insights reads", len(history.Listens))
	}
}

func TestDiscoveriesComebackAndWeeklyBuckets(t *testing.T) {
	f := fixture(t)
	for i := range 10 {
		f.play(t, 1, 1, 1, 1, at(t, "2024-01-02T03:00:00Z").Add(time.Hour*time.Duration(i)), 20_000, false, false, false)
	}
	sundayLocal := at(t, "2025-01-06T03:00:00Z")
	f.play(t, 1, 4, 2, 1, sundayLocal, 40_000, false, false, false)
	// This play is exactly at an end millisecond. A positive fractional
	// nanosecond after that millisecond should make it part of the window.
	f.play(t, 1, 4, 2, 1, sundayLocal.Add(time.Hour), 40_000, false, false, false)
	p := &v1.ListeningPeriod{Start: timestamppb.New(sundayLocal.Add(-time.Hour)), End: timestamppb.New(sundayLocal.Add(time.Hour + time.Nanosecond))}
	got, err := f.svc.GetDiscoveries(t.Context(), &v1.GetDiscoveriesRequest{Period: p, Step: v1.InsightStep_INSIGHT_STEP_WEEK})
	must(t, err)
	rows := got.Discoveries.ArtistComebacks
	steps := got.Discoveries.Steps
	if len(rows) != 1 || rows[0].FirstPlayedAt.AsTime() != sundayLocal || rows[0].Item.Id != "known" ||
		rows[0].LastPlayedBeforePeriod.AsTime() != at(t, "2024-01-02T12:00:00Z") ||
		len(steps) != 1 || steps[0].Date != "2025-01-05" || steps[0].NewTrackListens != 2 {
		t.Fatalf("weekly discovery or comeback = %v", got)
	}
}

func TestTrendGranularityAndUncreditedPlays(t *testing.T) {
	f := fixture(t)
	ctx := t.Context()
	f.play(t, 1, 1, 1, 1, at(t, "2010-01-12T12:00:00Z"), 45_000, false, false, false)
	_, err := f.db.ExecContext(ctx, `
		INSERT INTO listens (user_id, track_id, original_track_id, album_id, played_at_ms, duration_ms)
		VALUES (1, 2, 2, 1, ?, 45000)`, at(t, "2025-03-12T12:00:00Z").UnixMilli())
	must(t, err)
	requested, expected := v1.InsightStep_INSIGHT_STEP_DAY, v1.InsightStep_INSIGHT_STEP_MONTH
	habits, err := f.svc.GetHabits(ctx, &v1.GetHabitsRequest{Step: requested})
	must(t, err)
	if habits.TrendStep != expected || habits.NewTracks != 2 || habits.NewArtists != 1 ||
		len(habits.Variety) != 2 || habits.Variety[1].DistinctArtists != 0 {
		t.Fatalf("habits granularity or uncredited plays = %v", habits)
	}
	taste, err := f.svc.GetTaste(ctx, &v1.GetTasteRequest{Step: requested})
	must(t, err)
	if taste.TrendStep != expected {
		t.Fatalf("taste granularity = %v", taste.TrendStep)
	}
	discoveries, err := f.svc.GetDiscoveries(ctx, &v1.GetDiscoveriesRequest{Step: requested})
	must(t, err)
	if discoveries.TrendStep != expected || discoveries.Discoveries.NewArtists != 1 ||
		discoveries.Discoveries.NewTracks != 2 || len(discoveries.Discoveries.Steps) != 2 {
		t.Fatalf("discoveries granularity or uncredited plays = %v", discoveries)
	}
}

func TestAnniversaryUsesLeapDay(t *testing.T) {
	f := fixture(t)
	f.svc.now = func() time.Time { return at(t, "2028-03-01T04:30:00Z") }
	f.play(t, 1, 1, 1, 1, at(t, "2024-03-01T04:59:59Z"), 20_000, false, false, false)
	f.play(t, 1, 1, 1, 1, at(t, "2024-03-01T05:00:00Z"), 20_000, false, false, false)
	f.play(t, 1, 1, 1, 1, at(t, "2025-03-01T04:59:59Z"), 20_000, false, false, false)
	got, err := f.svc.GetOnThisDay(t.Context(), &v1.GetOnThisDayRequest{})
	must(t, err)
	if got.Date != "2028-02-29" || len(got.Anniversaries) != 1 ||
		got.Anniversaries[0].Date != "2024-02-29" || got.Anniversaries[0].Listens != 1 {
		t.Fatalf("leap day anniversaries = %v", got)
	}
}

func TestDayPartTieUsesSpotifyIDAtListCutoff(t *testing.T) {
	f := fixture(t)
	noon := at(t, "2025-03-01T17:00:00Z")
	f.play(t, 1, 2, 2, 2, noon, 40_000, false, false, false)
	f.play(t, 1, 4, 2, 1, noon, 40_000, false, false, false)
	got, err := f.svc.GetHabits(t.Context(), &v1.GetHabitsRequest{Limit: 1})
	must(t, err)
	if len(got.DayParts) != 1 || len(got.DayParts[0].Tracks) != 1 || got.DayParts[0].Tracks[0].Id != "familiar" {
		t.Fatalf("day-part ranking = %v", got.DayParts)
	}
}
