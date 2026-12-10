package listeningstory

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type storyFixture struct {
	t             *testing.T
	store         *storage.Store
	repo          *Repository
	owner, other  int64
	lead, feature int64
	album         int64
	a, alias, b   int64
}

func openStory(t *testing.T) storyFixture {
	t.Helper()
	ctx := t.Context()
	f := storyFixture{t: t}
	f.store = value[*storage.Store](t)(storage.Open(ctx, filepath.Join(t.TempDir(), "story.sqlite")))
	t.Cleanup(func() { _ = f.store.Close() })
	f.repo = New(f.store)
	requireOK(t, f.store.Write(ctx, func(tx *storage.Tx) error {
		addUser := func(id string) int64 {
			return value[storedb.User](t)(tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: id, DisplayName: id})).ID
		}
		f.owner, f.other = addUser("owner"), addUser("other")
		requireOK(t, tx.PutUserSettings(ctx, storedb.PutUserSettingsParams{
			UserID: f.owner, HistoryLine: true, PreferredStatsPeriod: "day", NbElements: 10,
			MetricUsed: "duration", DarkMode: "follow", DateFormat: "default",
			Timezone: sql.NullString{String: "Europe/Berlin", Valid: true}, WeekStartsOn: int64(time.Sunday),
		}))
		addArtist := func(id, metadata string) int64 {
			return value[storedb.Artist](t)(tx.UpsertArtist(ctx, storedb.UpsertArtistParams{
				SpotifyID: id, Name: id, MetadataJSON: metadata,
			})).ID
		}
		f.lead = addArtist("lead", `{"genres":["rock","pop"],"mbGenres":["jazz"]}`)
		f.feature = addArtist("feature", `{"genres":[],"mbGenres":["rock"]}`)
		f.album = value[storedb.Album](t)(tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{SpotifyID: "album", Name: "Album"})).ID
		addTrack := func(id string) int64 {
			return value[storedb.Track](t)(tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
				SpotifyID: id, Name: id, AlbumID: nullable(f.album),
			})).ID
		}
		f.a, f.alias, f.b = addTrack("a"), addTrack("alias"), addTrack("A")
		return tx.MergeTracks(ctx, f.alias, f.a)
	}))
	return f
}

func nullable(id int64) sql.NullInt64 {
	return sql.NullInt64{Int64: id, Valid: id != 0}
}

func utc(t *testing.T, at string) time.Time {
	t.Helper()
	return value[time.Time](t)(time.Parse(time.RFC3339, at))
}

func (f storyFixture) add(tx *storage.Tx, at time.Time, user, track, primary int64, duration uint32, copies int, removed, blacklisted bool, credits ...int64) {
	f.t.Helper()
	for range copies {
		value[int64](f.t)(tx.InsertListen(f.t.Context(), storage.ListenInput{
			UserID: user, OriginalTrackID: track, AlbumID: nullable(f.album), PrimaryArtistID: nullable(primary),
			ArtistIDs: credits, PlayedAt: at, DurationMS: duration, Removed: removed, ArtistBlacklisted: &blacklisted,
		}))
	}
}

func TestOnThisDayUsesLocalDateAndFirstFavourite(t *testing.T) {
	f := openStory(t)
	ctx := t.Context()
	requireOK(t, f.store.Write(ctx, func(tx *storage.Tx) error {
		at := utc(t, "2024-02-28T23:15:00Z") // February 29 in Berlin.
		f.add(tx, at, f.owner, f.alias, f.lead, 1, 2, false, false, f.lead)
		f.add(tx, at.Add(time.Hour), f.owner, f.b, f.feature, 1, 2, false, false, f.feature)
		f.add(tx, at.Add(time.Hour), f.owner, f.b, f.feature, 1, 3, true, false)
		f.add(tx, at.Add(time.Hour), f.owner, f.b, f.feature, 1, 3, false, true)
		f.add(tx, at, f.other, f.b, f.feature, 1, 10, false, false)
		f.add(tx, at.Add(-time.Hour), f.owner, f.b, f.feature, 1, 10, false, false)
		f.add(tx, utc(t, "2020-02-29T21:59:00Z"), f.owner, f.b, f.feature, 1, 1, false, false)
		f.add(tx, utc(t, "2028-02-28T23:05:00Z"), f.owner, f.b, f.feature, 1, 10, false, false)
		return nil
	}))
	out := value[OnThisDayResult](t)(f.repo.OnThisDay(ctx, Options{UserID: f.owner, InstanceTimezone: time.UTC, Now: utc(t, "2028-02-28T23:15:00Z")}))
	want := OnThisDayResult{stats.DateDay(2028, time.February, 29), []Anniversary{
		{stats.DateDay(2024, time.February, 29), 4, "a", 2},
		{stats.DateDay(2020, time.February, 29), 1, "A", 1},
	}}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("on this day = %+v, want %+v", out, want)
	}
}

func TestErasAndFavouritesUseRecordedPrimaryArtist(t *testing.T) {
	f := openStory(t)
	ctx := t.Context()
	requireOK(t, f.store.Write(ctx, func(tx *storage.Tx) error {
		for _, at := range []string{"2023-12-31T23:05:00Z", "2024-01-31T23:05:00Z", "2024-02-29T23:05:00Z"} {
			date := utc(t, at)
			f.add(tx, date, f.owner, f.alias, f.lead, 1, 12, false, false, f.lead, f.feature)
			f.add(tx, date, f.owner, f.b, f.lead, 1, 12, false, false, f.lead)
			f.add(tx, date, f.owner, f.alias, f.feature, 1, 6, false, false, f.feature)
			f.add(tx, date, f.owner, f.alias, 0, 1, 1, false, false)
			f.add(tx, date, f.owner, f.b, f.feature, 1, 50, false, true)
		}
		f.add(tx, utc(t, "2025-01-07T09:00:00Z"), f.owner, f.b, f.feature, 1, 1, true, false)
		return nil
	}))
	now := utc(t, "2025-01-07T09:00:00Z")
	opts := Options{UserID: f.owner, Now: now}
	eras := value[ErasResult](t)(f.repo.Eras(ctx, opts))
	from, to := DateMonth(2024, time.January), DateMonth(2024, time.March)
	wantEras := ErasResult{
		First: &from, Last: &to,
		Artists: []ArtistEra{{Era{"lead", from, to, 72, 93}, "a"}},
		Genres:  []GenreEra{{Era{"rock", from, to, 90, 93}, []string{"lead", "feature"}}},
	}
	if !reflect.DeepEqual(eras, wantEras) {
		t.Fatalf("eras = %+v, want %+v", eras, wantEras)
	}
	forgotten := value[ForgottenResult](t)(f.repo.Forgotten(ctx, opts, 182, 2))
	last := utc(t, "2024-02-29T23:05:00Z")
	wantForgotten := ForgottenResult{
		Tracks:  []ForgottenItem{{"a", 57, last, from, 19}, {"A", 36, last, from, 12}},
		Artists: []ForgottenItem{{"lead", 72, last, from, 24}, {"feature", 18, last, from, 6}},
	}
	if !reflect.DeepEqual(forgotten, wantForgotten) {
		t.Fatalf("forgotten = %+v, want %+v", forgotten, wantForgotten)
	}
	// The last plays are exactly 182 elapsed days ago. A tied cutoff is ineligible.
	opts.Now = last.Add(182 * 24 * time.Hour)
	onBoundary := value[ForgottenResult](t)(f.repo.Forgotten(ctx, opts, 182, 2))
	if len(onBoundary.Tracks)+len(onBoundary.Artists) != 0 {
		t.Fatalf("forgotten on the cutoff = %+v", onBoundary)
	}
	loyal := value[LoyalResult](t)(f.repo.Loyal(ctx, opts, 2))
	wantLoyal := LoyalResult{
		Tracks:  []LoyalItem{{"a", 3, 57, from, []YearPlays{{2024, 57}}}, {"A", 3, 36, from, []YearPlays{{2024, 36}}}},
		Artists: []LoyalItem{{"lead", 3, 72, from, []YearPlays{{2024, 72}}}, {"feature", 3, 18, from, []YearPlays{{2024, 18}}}},
	}
	if !reflect.DeepEqual(loyal, wantLoyal) {
		t.Fatalf("loyal = %+v, want %+v", loyal, wantLoyal)
	}
}

func TestHookedCreditsAndDetailVisibility(t *testing.T) {
	f := openStory(t)
	ctx := t.Context()
	first := utc(t, "2024-01-06T23:00:00Z") // Sunday in Berlin.
	start := utc(t, "2024-07-06T22:00:00Z")
	requireOK(t, f.store.Write(ctx, func(tx *storage.Tx) error {
		for week := range 26 {
			f.add(tx, first.AddDate(0, 0, 7*week), f.owner, f.b, f.lead, 1, 25, false, false, f.lead)
		}
		f.add(tx, start, f.owner, f.alias, f.lead, 1, 11, false, false, f.lead, f.feature)
		// The legacy aggregation counts one row per actual credit.
		f.add(tx, start, f.owner, f.a, f.lead, 1, 1, false, false, f.lead, f.feature, f.feature)
		f.add(tx, start, f.owner, f.a, f.lead, 1, 1, false, true, f.lead, f.feature)
		f.add(tx, start, f.owner, f.a, f.lead, 1, 1, true, false, f.lead, f.feature)
		return nil
	}))
	opts := Options{UserID: f.owner, Now: start.Add(3 * 24 * time.Hour)}
	last := start.Add(25 * time.Hour)
	hooks := value[[]ListedPhase](t)(f.repo.HookedSongs(ctx, opts, start, last, 3, false))
	artists := value[[]ListedPhase](t)(f.repo.HookedArtists(ctx, opts, start, last, 3))
	if len(hooks) != 1 || hooks[0].ID != "a" || hooks[0].Plays != 12 || hooks[0].Start.String() != "2024-07-07" ||
		len(artists) != 1 || artists[0].ID != "feature" || artists[0].Plays != 13 {
		t.Fatalf("listed phases = songs %+v, artists %+v", hooks, artists)
	}
	song := value[*ItemPhases](t)(f.repo.SongPhases(ctx, opts, "alias"))
	feature := value[*ItemPhases](t)(f.repo.ArtistPhases(ctx, opts, "feature"))
	if song == nil || !reflect.DeepEqual(song.Weeks, []int64{13}) || song.Phases[0].Plays != 13 ||
		feature == nil || !reflect.DeepEqual(feature.Weeks, []int64{14}) || feature.Phases[0].Plays != 14 {
		t.Fatalf("detail phases = song %+v, artist %+v", song, feature)
	}
	before := value[[]ListedPhase](t)(f.repo.HookedSongs(ctx, opts, start.Add(-time.Hour), start, 3, false))
	if len(before) != 0 {
		t.Fatalf("exclusive local midnight end includes phases %+v", before)
	}
	summary := value[HookSummary](t)(f.repo.HookSummary(ctx, opts, start, last, ByMonth))
	if summary.Hooks != 1 || summary.AverageWeeks == nil || *summary.AverageWeeks != 1 ||
		!reflect.DeepEqual(summary.PerStep, []HookStep{{Year: 2024, Month: time.July, NewFinds: 1}}) {
		t.Fatalf("summary = %+v", summary)
	}
	years := value[[]YearHooks](t)(f.repo.HooksPerYear(ctx, opts, 1))
	if len(years) != 1 || years[0].Year != 2024 || len(years[0].Hooks) != 1 || years[0].Hooks[0].ID != "A" {
		t.Fatalf("strongest hook per year = %+v", years)
	}
}

func TestRecapComparesSameLocalDatesAndRankMetric(t *testing.T) {
	f := openStory(t)
	ctx := t.Context()
	requireOK(t, f.store.Write(ctx, func(tx *storage.Tx) error {
		f.add(tx, utc(t, "2023-12-31T23:00:00Z"), f.owner, f.b, f.feature, 5000, 1, false, false, f.feature)
		// The repeated featured credit counts once.
		f.add(tx, utc(t, "2024-02-29T08:00:00Z"), f.owner, f.alias, f.lead, 800, 1, false, false, f.lead, f.feature, f.feature)
		// A play whose credits leave out its primary artist counts for both.
		f.add(tx, utc(t, "2024-02-29T09:00:00Z"), f.owner, f.b, f.feature, 100, 2, false, false, f.lead)
		f.add(tx, utc(t, "2024-02-29T10:00:00Z"), f.owner, f.b, f.feature, 8000, 1, false, false, f.feature)
		// A play without credits counts for its primary artist.
		f.add(tx, utc(t, "2023-02-28T08:00:00Z"), f.owner, f.a, f.lead, 100, 1, false, false)
		f.add(tx, utc(t, "2023-02-28T09:00:00Z"), f.owner, f.b, f.feature, 400, 1, false, false, f.feature)
		f.add(tx, utc(t, "2023-02-28T09:00:00Z"), f.owner, f.b, f.feature, 5000, 1, false, true, f.feature)
		f.add(tx, utc(t, "2023-02-28T10:00:00Z"), f.owner, f.b, f.feature, 6000, 1, false, false, f.feature)
		return nil
	}))
	recap := value[RecapResult](t)(f.repo.Recap(ctx, Options{UserID: f.owner, Now: utc(t, "2024-02-29T10:00:00Z")}, 2024))
	if !recap.Window.SoFar || !recap.Window.Previous.End.Equal(utc(t, "2023-02-28T10:00:00Z")) ||
		recap.Current.Counts != (stats.Counts{Plays: 3, DurationMS: 1000}) ||
		recap.Previous.Counts != (stats.Counts{Plays: 2, DurationMS: 500}) ||
		recap.GoldenHour == nil || *recap.GoldenHour != 9 || recap.DurationChange == nil || *recap.DurationChange != 100 {
		t.Fatalf("recap totals and dates = %+v", recap)
	}
	want := []RankMove{
		{RecapItem{"a", stats.Counts{Plays: 1, DurationMS: 800}}, 1, 2},
		{RecapItem{"A", stats.Counts{Plays: 2, DurationMS: 200}}, 2, 1},
	}
	// Featured artists get the full play, as on the artist ranking. The tie
	// breaks on Spotify ID.
	wantArtists := []RankMove{
		{RecapItem{"feature", stats.Counts{Plays: 3, DurationMS: 1000}}, 1, 1},
		{RecapItem{"lead", stats.Counts{Plays: 3, DurationMS: 1000}}, 2, 2},
	}
	if !reflect.DeepEqual(recap.Tracks.Current, want) || len(recap.Tracks.Dropped) != 0 || !reflect.DeepEqual(recap.Artists.Current, wantArtists) {
		t.Fatalf("recap tracks = %+v, artists = %+v", recap.Tracks, recap.Artists)
	}
}
