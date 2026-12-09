package readstats

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type fixture struct {
	store                 *storage.Store
	path                  string
	repo                  *Repository
	owner, peer           int64
	empty, outsider       int64
	merged, alias         storedb.Track
	other, onlyAway       storedb.Track
	single, release       storedb.Album
	main, collaborator    storedb.Artist
	first, repeated, last time.Time
	firstID, repeatedID   int64
}

func check[T any](t testing.TB, value T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func fixtureValue[T any](t testing.TB) func(T, error) T {
	t.Helper()
	return func(value T, err error) T {
		t.Helper()
		return check(t, value, err)
	}
}

func utc(t testing.TB, value string) time.Time {
	t.Helper()
	return fixtureValue[time.Time](t)(time.Parse(time.RFC3339Nano, value))
}

func id(value int64) sql.NullInt64 {
	return sql.NullInt64{Int64: value, Valid: true}
}

func newFixture(t testing.TB) fixture {
	t.Helper()
	ctx := context.Background()
	f := fixture{path: filepath.Join(t.TempDir(), "stats.sqlite")}
	f.store = fixtureValue[*storage.Store](t)(storage.Open(ctx, f.path))
	t.Cleanup(func() { _ = f.store.Close() })
	f.repo = New(f.store)
	f.first = utc(t, "2024-10-27T00:15:00Z")
	f.repeated = utc(t, "2024-10-27T01:15:00Z")
	f.last = utc(t, "2024-10-27T02:15:00Z")

	err := f.store.Write(ctx, func(tx *storage.Tx) error {
		addUser := func(name string) int64 {
			row := fixtureValue[storedb.User](t)(tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: name, DisplayName: name}))
			return row.ID
		}
		f.owner, f.peer, f.empty, f.outsider = addUser("owner"), addUser("peer"), addUser("empty"), addUser("outsider")
		if err := tx.PutUserSettings(ctx, storedb.PutUserSettingsParams{
			UserID: f.owner, HistoryLine: true, PreferredStatsPeriod: "day", NbElements: 10,
			MetricUsed: "number", DarkMode: "follow", DateFormat: "default",
			Timezone: sql.NullString{String: "Europe/Paris", Valid: true}, WeekStartsOn: int64(time.Sunday),
		}); err != nil {
			return err
		}
		addArtist := func(name string) storedb.Artist {
			return fixtureValue[storedb.Artist](t)(tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: name, Name: name}))
		}
		f.main, f.collaborator = addArtist("main"), addArtist("feature")
		addAlbum := func(name string) storedb.Album {
			return fixtureValue[storedb.Album](t)(tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{SpotifyID: name, Name: name, CoverURL: name + ".jpg"}))
		}
		f.single, f.release = addAlbum("single"), addAlbum("release")
		addTrack := func(name string, album int64) storedb.Track {
			return fixtureValue[storedb.Track](t)(tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
				SpotifyID: name, Name: name, AlbumID: id(album), DurationMS: 9999,
			}))
		}
		f.merged = addTrack("z-merged", f.release.ID)
		f.alias = addTrack("alias", f.single.ID)
		f.other = addTrack("a-other", f.single.ID)
		f.onlyAway = addTrack("only-away", f.release.ID)
		if err := tx.ReplaceTrackArtists(ctx, f.merged.ID, []int64{f.collaborator.ID, f.main.ID}); err != nil {
			return err
		}
		if err := tx.ReplaceAlbumArtists(ctx, f.release.ID, []int64{f.collaborator.ID}); err != nil {
			return err
		}
		add := func(user, track int64, album, artist sql.NullInt64, credits []int64, at time.Time, ms uint32, removed, blacklisted bool) int64 {
			return fixtureValue[int64](t)(tx.InsertListen(ctx, storage.ListenInput{
				UserID: user, OriginalTrackID: track, AlbumID: album, PrimaryArtistID: artist,
				ArtistIDs: credits, PlayedAt: at, DurationMS: ms, Removed: removed, ArtistBlacklisted: &blacklisted,
			}))
		}
		credits := []int64{f.main.ID, f.collaborator.ID, f.collaborator.ID}
		f.firstID = add(f.owner, f.alias.ID, id(f.single.ID), id(f.main.ID), credits, f.first, 110, false, false)
		f.repeatedID = add(f.owner, f.merged.ID, id(f.release.ID), id(f.main.ID), credits, f.repeated, 90, false, false)
		add(f.owner, f.other.ID, id(f.single.ID), id(f.main.ID), credits, f.last, 500, false, false)
		add(f.owner, f.onlyAway.ID, id(f.single.ID), id(f.main.ID), credits, f.last, 1000, false, true)
		add(f.owner, f.alias.ID, id(f.single.ID), id(f.main.ID), credits, f.last.Add(time.Hour), 2000, true, false)
		add(f.owner, f.other.ID, sql.NullInt64{}, sql.NullInt64{}, nil, f.last, 50, false, false)
		add(f.peer, f.alias.ID, id(f.single.ID), id(f.main.ID), credits, f.first, 70, false, false)
		add(f.peer, f.merged.ID, id(f.release.ID), id(f.main.ID), credits, f.first, 70, false, true)
		add(f.outsider, f.merged.ID, id(f.release.ID), id(f.collaborator.ID), credits, f.first, 4000, false, false)
		return tx.MergeTracks(ctx, f.alias.ID, f.merged.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestOverviewVisibilityTimeAndDST(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	scope := Scope{UserID: f.owner}
	overview := fixtureValue[Overview](t)(f.repo.Overview(ctx, scope, OverviewOptions{Size: Hour, Now: f.last}))
	if overview.Counts != (stats.Counts{Plays: 4, DurationMS: 750}) ||
		overview.DistinctTracks != 2 || overview.DistinctAlbums != 3 || overview.DistinctArtists != 2 ||
		overview.Clump != 2 || overview.Timezone != "Europe/Paris" || overview.Streaks.Current != 1 {
		t.Fatalf("overview = %+v", overview)
	}
	day := stats.DateDay(2024, time.October, 27)
	wantTimeline := []TimeBucket{
		{Day: day, Hour: 2, Counts: stats.Counts{Plays: 2, DurationMS: 200}},
		{Day: day, Hour: 3, Counts: stats.Counts{Plays: 2, DurationMS: 550}},
	}
	if !reflect.DeepEqual(overview.Timeline, wantTimeline) {
		t.Fatalf("timeline = %+v, want %+v", overview.Timeline, wantTimeline)
	}
	wantHeatmap := []stats.HeatmapCell{
		{Weekday: 7, Hour: 2, Counts: wantTimeline[0].Counts},
		{Weekday: 7, Hour: 3, Counts: wantTimeline[1].Counts},
	}
	if !reflect.DeepEqual(overview.Heatmap, wantHeatmap) {
		t.Fatalf("heatmap = %+v, want %+v", overview.Heatmap, wantHeatmap)
	}
	weekly := fixtureValue[Overview](t)(f.repo.Overview(ctx, scope, OverviewOptions{Size: Week, Now: f.last}))
	if len(weekly.Timeline) != 1 || weekly.Timeline[0].Day != day {
		t.Fatalf("Sunday week = %+v", weekly.Timeline)
	}
	peer := fixtureValue[Overview](t)(f.repo.Overview(ctx, Scope{UserID: f.peer}, OverviewOptions{Size: Hour, InstanceTimezone: fixtureValue[*time.Location](t)(time.LoadLocation("Asia/Kathmandu"))}))
	if peer.Plays != 1 || peer.Timeline[0].Hour != 6 || peer.DurationMS != 70 {
		t.Fatalf("peer overview = %+v", peer)
	}

	window := Scope{UserID: f.owner, Period: Period{Start: &f.first, End: &f.last}}
	dates := fixtureValue[*DateRange](t)(f.repo.VisibleDateRange(ctx, window))
	if dates == nil || !dates.First.Equal(f.repeated) || !dates.Last.Equal(f.repeated) {
		t.Fatalf("open-interval dates = %+v", dates)
	}
	end := f.last.Add(time.Nanosecond)
	window.Period.End = &end
	dates = fixtureValue[*DateRange](t)(f.repo.VisibleDateRange(ctx, window))
	if dates == nil || !dates.First.Equal(f.repeated) || !dates.Last.Equal(f.last) {
		t.Fatalf("sub-millisecond end dates = %+v", dates)
	}
	if got := fixtureValue[*DateRange](t)(f.repo.VisibleDateRange(ctx, Scope{UserID: f.empty})); got != nil {
		t.Fatalf("empty date range = %+v", got)
	}
}

func TestOverviewSpringForward(t *testing.T) {
	f := newFixture(t)
	start := utc(t, "2024-03-31T00:00:00Z")
	end := utc(t, "2024-03-31T02:00:00Z")
	err := f.store.Write(t.Context(), func(tx *storage.Tx) error {
		for _, at := range []time.Time{start.Add(30 * time.Minute), start.Add(90 * time.Minute)} {
			if _, err := tx.InsertListen(t.Context(), storage.ListenInput{
				UserID: f.owner, OriginalTrackID: f.alias.ID, PlayedAt: at, DurationMS: 1000,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{UserID: f.owner, Period: Period{Start: &start, End: &end}}
	overview := fixtureValue[Overview](t)(f.repo.Overview(t.Context(), scope, OverviewOptions{Size: Hour, Now: end}))
	if len(overview.Timeline) != 2 || overview.Timeline[0].Hour != 1 || overview.Timeline[1].Hour != 3 ||
		overview.Timeline[0].Plays != 1 || overview.Timeline[1].Plays != 1 {
		t.Fatalf("spring forward timeline = %+v", overview.Timeline)
	}
}

func TestTopAndCollaborative(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	for _, tc := range []struct {
		kind                      ItemKind
		metric                    Metric
		first                     string
		plays, duration, distinct int64
	}{
		{Song, Plays, f.other.SpotifyID, 2, 550, 1},
		{Song, Duration, f.other.SpotifyID, 2, 550, 1},
		{Album, Duration, f.single.SpotifyID, 2, 610, 2},
		{Artist, Plays, f.main.SpotifyID, 3, 700, 2},
	} {
		top := fixtureValue[TopPage](t)(f.repo.Top(ctx, TopQuery{Scope: Scope{UserID: f.owner}, Kind: tc.kind, Metric: tc.metric, Limit: 1}))
		if top.Totals != (stats.Counts{Plays: 4, DurationMS: 750}) || len(top.Items) != 1 {
			t.Fatalf("top %s/%s = %+v", tc.kind, tc.metric, top)
		}
		item := top.Items[0]
		if item.Item.ID != tc.first || item.Plays != tc.plays || item.DurationMS != tc.duration || item.DistinctSongs != tc.distinct {
			t.Fatalf("top %s/%s item = %+v", tc.kind, tc.metric, item)
		}
	}
	songs := fixtureValue[TopPage](t)(f.repo.Top(ctx, TopQuery{Scope: Scope{UserID: f.owner}, Kind: Song, Metric: Plays, Limit: 1, Offset: 1}))
	song := songs.Items[0]
	if song.Item.ID != f.merged.SpotifyID || song.Item.Album.ID != f.release.SpotifyID ||
		song.Item.Artists[0].ID != f.collaborator.SpotifyID || song.DurationMS != 200 || song.Item.DurationMS != 9999 {
		t.Fatalf("canonical song = %+v", song)
	}
	middle := f.first.Add(time.Minute)
	query := TopQuery{Scope: Scope{UserID: f.owner, Period: Period{Start: &middle}}, Kind: Song, Metric: Plays, Limit: 1, Offset: 8}
	empty := fixtureValue[TopPage](t)(f.repo.Top(ctx, query))
	if len(empty.Items) != 0 || empty.Totals.Plays != 3 {
		t.Fatalf("empty page = %+v", empty)
	}

	queryC := CollaborativeQuery{UserIDs: []int64{f.owner, f.peer, f.empty, f.owner}, Kind: Album, Mode: stats.CollaborativeAverage, Limit: 5}
	shared := fixtureValue[CollaborativeRanking](t)(f.repo.Collaborative(ctx, queryC))
	collab := shared.Items
	// The empty account played nothing, so no album is shared by all three.
	if shared.Shared != 0 || len(collab) != 3 || collab[0].SpotifyID != f.single.SpotifyID || collab[0].Average != 0.5 ||
		collab[0].Counts != (stats.Counts{Plays: 3, DurationMS: 680}) ||
		collab[0].Minimum != 0 || collab[0].Users[f.owner] != (stats.UserShare{Plays: 2, Share: .5}) ||
		collab[0].Users[f.peer] != (stats.UserShare{Plays: 1, Share: 1}) || len(collab[0].Users) != 3 ||
		collab[1].SpotifyID != "" || collab[1].Item != nil || math.Abs(collab[1].Average-1.0/12.0) > 1e-12 {
		t.Fatalf("collaborative top = %+v", collab)
	}

	queryC.Kind, queryC.Mode, queryC.UserIDs = Song, stats.CollaborativeMinimum, []int64{f.owner, f.peer}
	shared = fixtureValue[CollaborativeRanking](t)(f.repo.Collaborative(ctx, queryC))
	collab = shared.Items
	if shared.Shared != 1 || len(collab) != 2 || collab[0].SpotifyID != f.merged.SpotifyID || collab[0].Minimum != .5 || collab[1].Minimum != 0 {
		t.Fatalf("minimum song ranking = %+v", collab)
	}
	err := f.store.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.InsertListen(ctx, storage.ListenInput{
			UserID: f.owner, OriginalTrackID: f.merged.ID, AlbumID: id(f.release.ID), PlayedAt: f.last, DurationMS: 1,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	ranking := TopQuery{Scope: Scope{UserID: f.owner}, Kind: Song, Metric: Plays, Limit: 1}
	byPlays := fixtureValue[TopPage](t)(f.repo.Top(ctx, ranking))
	ranking.Metric = Duration
	byDuration := fixtureValue[TopPage](t)(f.repo.Top(ctx, ranking))
	if byPlays.Items[0].Item.ID != f.merged.SpotifyID || byDuration.Items[0].Item.ID != f.other.SpotifyID {
		t.Fatalf("metric ordering: plays %+v, duration %+v", byPlays.Items, byDuration.Items)
	}
}

func TestDetailCalendarMatchesDetailTotals(t *testing.T) {
	f := newFixture(t)
	start := f.first.Add(-time.Nanosecond)
	end := f.last.Add(time.Nanosecond)
	for _, tc := range []struct {
		kind   ItemKind
		id     string
		counts stats.Counts
	}{
		{Song, f.alias.SpotifyID, stats.Counts{Plays: 2, DurationMS: 200}},
		{Album, f.single.SpotifyID, stats.Counts{Plays: 3, DurationMS: 1610}},
		{Artist, f.collaborator.SpotifyID, stats.Counts{Plays: 4, DurationMS: 1700}},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			detail := fixtureValue[Detail](t)(f.repo.Detail(t.Context(), DetailQuery{
				Scope: Scope{UserID: f.owner, Period: Period{Start: &start, End: &end}},
				Kind:  tc.kind, SpotifyID: tc.id, IncludeDays: true, InstanceTimezone: time.FixedZone("west", -8*3600),
			}))
			want := []stats.DailyListening{{Day: stats.DateDay(2024, time.October, 27), Counts: tc.counts}}
			if detail.Counts != tc.counts || !reflect.DeepEqual(detail.Days, want) {
				t.Fatalf("detail counts = %+v, days = %+v, want %+v", detail.Counts, detail.Days, want)
			}
		})
	}
}

func TestDetailsPlaybackAndRanks(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	scope := Scope{UserID: f.owner}
	artistQ := DetailQuery{Scope: scope, Kind: Artist, SpotifyID: f.collaborator.SpotifyID}
	feature := fixtureValue[Detail](t)(f.repo.Detail(ctx, artistQ))
	if feature.Plays != 4 || feature.DurationMS != 1700 || feature.PrimaryPlays != 0 || feature.FeaturedPlays != 4 ||
		feature.DistinctSongs != 3 || feature.First.ID != f.firstID || !feature.Last.ArtistBlacklisted ||
		len(feature.TopAlbums) != 2 || feature.TopAlbums[0].Item.ID != f.single.SpotifyID || feature.TopAlbums[0].Plays != 3 {
		t.Fatalf("featured artist = %+v", feature)
	}
	rank := fixtureValue[*DetailRank](t)(f.repo.DetailRank(ctx, artistQ))
	if rank != nil {
		t.Fatalf("featured artist rank = %+v", rank)
	}
	artistQ.SpotifyID = f.main.SpotifyID
	rank = fixtureValue[*DetailRank](t)(f.repo.DetailRank(ctx, artistQ))
	if rank.Position != 1 || rank.Population != 2 || rank.Neighbors[0].Plays != 4 {
		t.Fatalf("primary artist rank = %+v", rank)
	}

	album := fixtureValue[Detail](t)(f.repo.Detail(ctx, DetailQuery{Scope: scope, Kind: Album, SpotifyID: f.release.SpotifyID, GroupLimit: 1}))
	if album.Plays != 1 || album.DurationMS != 90 || album.First.ID != f.repeatedID || album.Last.ID != f.repeatedID ||
		len(album.Elsewhere) != 2 || album.Elsewhere[0].Track.ID != f.onlyAway.SpotifyID ||
		!album.Elsewhere[0].OnlyElsewhere || album.Elsewhere[1].OnlyElsewhere || album.Elsewhere[1].DurationMS != 110 {
		t.Fatalf("album detail = %+v", album)
	}

	songQ := DetailQuery{Scope: scope, Kind: Song, SpotifyID: f.alias.SpotifyID}
	song := fixtureValue[Detail](t)(f.repo.Detail(ctx, songQ))
	if song.Item.ID != f.merged.SpotifyID || song.Plays != 2 || song.DurationMS != 200 ||
		len(song.Recent) != 2 || song.First.OriginalTrackID != f.alias.SpotifyID ||
		song.First.Album.ID != f.single.SpotifyID || song.First.Track.Album.ID != f.release.SpotifyID ||
		song.First.PrimaryArtistID != f.main.SpotifyID || song.First.Artists[1].ID != f.collaborator.SpotifyID {
		t.Fatalf("song detail = %+v", song)
	}
	songQ.UserID = f.peer
	tied := fixtureValue[Detail](t)(f.repo.Detail(ctx, songQ))
	if len(tied.Recent) != 2 || tied.First.ID >= tied.Last.ID || tied.Recent[0].ID != tied.Last.ID ||
		tied.Recent[1].ID != tied.First.ID || !tied.First.PlayedAt.Equal(tied.Last.PlayedAt) {
		t.Fatalf("song playback with tied timestamps = %+v", tied)
	}
	songQ.UserID = f.empty
	empty := fixtureValue[Detail](t)(f.repo.Detail(ctx, songQ))
	if empty.Item.ID != f.merged.SpotifyID || empty.Dates != nil || empty.Plays != 0 {
		t.Fatalf("empty song detail = %+v", empty)
	}
	songQ.SpotifyID = "missing"
	if _, err := f.repo.Detail(ctx, songQ); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing catalog error = %v", err)
	}
}

func TestSessionsAndSnapshot(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	sessions := fixtureValue[[]Session](t)(f.repo.Sessions(ctx, Scope{UserID: f.owner}, DefaultSessionGap, 3))
	if len(sessions) != 3 || sessions[0].ElapsedMS != 110 || sessions[1].ElapsedMS != 90 || sessions[2].ElapsedMS != 50 {
		t.Fatalf("sessions = %+v", sessions)
	}
	listen := sessions[0].Listens[0]
	if listen.Track.ID != f.merged.SpotifyID || listen.Album.ID != f.single.SpotifyID || listen.PrimaryArtistID != f.main.SpotifyID ||
		listen.Track.Album.ID != f.release.SpotifyID || listen.Artists[1].ID != f.collaborator.SpotifyID {
		t.Fatalf("session playback = %+v", listen)
	}
	tied := sessions[2].Listens
	if len(tied) != 2 || tied[0].ID >= tied[1].ID || tied[0].DurationMS != 500 || tied[1].DurationMS != 50 {
		t.Fatalf("same-time session playback = %+v", tied)
	}

	err := f.store.ReadStats(ctx, func(q *storedb.Queries) error {
		args := storedb.GetVisibleStatsTotalsParams{UserID: f.owner, FirstMS: math.MinInt64, LastMS: math.MaxInt64}
		before := fixtureValue[storedb.GetVisibleStatsTotalsRow](t)(q.GetVisibleStatsTotals(ctx, args))
		changed := fixtureValue[int64](t)(f.store.SetListensRemoved(ctx, f.owner, []int64{f.firstID}, true))
		after := fixtureValue[storedb.GetVisibleStatsTotalsRow](t)(q.GetVisibleStatsTotals(ctx, args))
		if changed != 1 || before != after || after.Plays != 4 {
			t.Fatalf("snapshot counts = before %+v after %+v, changed %d", before, after, changed)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	dates := fixtureValue[*DateRange](t)(f.repo.VisibleDateRange(ctx, Scope{UserID: f.owner}))
	if !dates.First.Equal(f.repeated) {
		t.Fatalf("snapshot after commit = %+v", dates)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.repo.Sessions(canceled, Scope{UserID: f.owner}, DefaultSessionGap, 2); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled sessions = %v", err)
	}
}

func TestDetailSummaryRequiresAllTimeHistory(t *testing.T) {
	f := newFixture(t)
	query := DetailQuery{
		Scope: Scope{UserID: f.owner}, Kind: Artist, SpotifyID: f.collaborator.SpotifyID,
		IncludeDays: true, SummaryOnly: true, RequireHistory: true,
	}
	detail := fixtureValue[Detail](t)(f.repo.Detail(t.Context(), query))
	if detail.Plays != 4 || detail.Dates == nil || !detail.Dates.First.Equal(f.first) ||
		len(detail.TopSongs) != 3 || len(detail.Days) != 1 || detail.Days[0].Plays != 4 ||
		detail.First != nil || detail.Last != nil || detail.TopAlbums != nil || detail.Recent != nil {
		t.Fatalf("unexpected summary: %+v", detail)
	}

	query.Kind, query.SpotifyID = Album, f.release.SpotifyID
	album := fixtureValue[Detail](t)(f.repo.Detail(t.Context(), query))
	if album.Plays != 1 || album.Elsewhere != nil || len(album.TopSongs) != 1 {
		t.Fatalf("unexpected album summary: %+v", album)
	}

	start := f.last.Add(24 * time.Hour)
	query.Period.Start = &start
	emptyPeriod := fixtureValue[Detail](t)(f.repo.Detail(t.Context(), query))
	if emptyPeriod.Item.ID != f.release.SpotifyID || emptyPeriod.Plays != 0 || emptyPeriod.Dates != nil {
		t.Fatalf("unexpected summary for a period with no plays: %+v", emptyPeriod)
	}

	query.UserID = f.empty
	if _, err := f.repo.Detail(t.Context(), query); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("hidden item error = %v, want sql.ErrNoRows", err)
	}
}
