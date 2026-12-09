package stats

import (
	"slices"
	"testing"
	"time"
)

func TestListeningOverview(t *testing.T) {
	loc := zone(t, "Europe/Berlin")
	listens := []Listen{
		{PlayedAt: instant(t, "2024-10-27T01:15:00Z"), DurationMS: 30, TrackID: "a", AlbumID: "deluxe", PrimaryArtistID: "art"},
		{PlayedAt: instant(t, "2024-10-26T22:15:00Z"), DurationMS: 10, TrackID: "b", AlbumID: "single", PrimaryArtistID: "art"},
		{PlayedAt: instant(t, "2024-10-27T00:15:00Z"), DurationMS: 20, TrackID: "a", AlbumID: "single", PrimaryArtistID: "art"},
		{PlayedAt: instant(t, "2024-10-27T23:15:00Z"), DurationMS: 60, TrackID: "b", AlbumID: "single", PrimaryArtistID: "other"},
	}
	sunday, monday := parseDay(t, "2024-10-27"), parseDay(t, "2024-10-28")
	got := SummarizeListening(listens, loc, instant(t, "2024-10-29T12:00:00Z"))
	assertEqual(t, got, ListeningOverview{
		Counts:          Counts{Plays: 4, DurationMS: 120},
		DistinctTracks:  2,
		DistinctAlbums:  2,
		DistinctArtists: 2,
		Days: []DailyListening{
			{Day: sunday, Counts: Counts{Plays: 3, DurationMS: 60}},
			{Day: monday, Counts: Counts{Plays: 1, DurationMS: 60}},
		},
		BusiestDay: &DailyListening{Day: sunday, Counts: Counts{Plays: 3, DurationMS: 60}},
		Heatmap: []HeatmapCell{
			{Weekday: 1, Hour: 0, Counts: Counts{Plays: 1, DurationMS: 60}},
			{Weekday: 7, Hour: 0, Counts: Counts{Plays: 1, DurationMS: 10}},
			{Weekday: 7, Hour: 2, Counts: Counts{Plays: 2, DurationMS: 50}},
		},
		Streaks: Streaks{Longest: &Streak{Start: sunday, End: monday, Days: 2}, Current: 2},
		Clump:   1.5,
	})
	assertEqual(t, SummarizeListeningSeq(slices.Values(listens), loc, instant(t, "2024-10-29T12:00:00Z")), got)
	assertEqual(t, SummarizeListening(nil, loc, time.Time{}), ListeningOverview{Clump: 1})
}

func TestHalfHourZonesAndSpringForward(t *testing.T) {
	for _, test := range []struct {
		zone        string
		first, next string
		wantDays    []string
		wantCells   []HeatmapCell
	}{
		{
			zone: "Asia/Kolkata", first: "2025-01-04T18:29:00Z", next: "2025-01-04T18:30:00Z",
			wantDays: []string{"2025-01-04", "2025-01-05"},
			wantCells: []HeatmapCell{
				{Weekday: 6, Hour: 23, Counts: Counts{Plays: 1}},
				{Weekday: 7, Hour: 0, Counts: Counts{Plays: 1}},
			},
		},
		{
			zone: "Europe/Berlin", first: "2024-03-31T00:59:00Z", next: "2024-03-31T01:00:00Z",
			wantDays: []string{"2024-03-31"},
			wantCells: []HeatmapCell{
				{Weekday: 7, Hour: 1, Counts: Counts{Plays: 1}},
				{Weekday: 7, Hour: 3, Counts: Counts{Plays: 1}},
			},
		},
		{
			// The clock jumps from 01:59 to 02:30.
			zone: "Australia/Lord_Howe", first: "2024-10-05T15:29:00Z", next: "2024-10-05T15:30:00Z",
			wantDays: []string{"2024-10-06"},
			wantCells: []HeatmapCell{
				{Weekday: 7, Hour: 1, Counts: Counts{Plays: 1}},
				{Weekday: 7, Hour: 2, Counts: Counts{Plays: 1}},
			},
		},
	} {
		t.Run(test.zone, func(t *testing.T) {
			first, next := instant(t, test.first), instant(t, test.next)
			got := SummarizeListening([]Listen{{PlayedAt: first}, {PlayedAt: next}}, zone(t, test.zone), next)
			days := make([]string, 0, len(got.Days))
			for _, row := range got.Days {
				days = append(days, row.Day.String())
			}
			assertEqual(t, days, test.wantDays)
			assertEqual(t, got.Heatmap, test.wantCells)
		})
	}
}

func TestWeekStartAndArtistOrder(t *testing.T) {
	day := parseDay(t, "1969-12-28")
	year, month, date := day.Date()
	assertEqual(t, DateDay(year, month, date), day)
	assertEqual(t, day.WeekStart(time.Wednesday).String(), "1969-12-24")
	step := ArtistStep{
		Day:    day,
		Counts: Counts{Plays: 4, DurationMS: 15},
		Artists: map[string]Counts{
			"":   {Plays: 1, DurationMS: 9},
			"Z1": {Plays: 1, DurationMS: 3},
			"a1": {Plays: 1, DurationMS: 2},
			"A1": {Plays: 1, DurationMS: 1},
		},
	}
	weeks := MergeDaysIntoWeeks([]ArtistStep{step}, time.Wednesday)
	assertEqual(t, weeks[0].Counts, step.Counts)
	assertEqual(t, weeks[0].Artists, step.Artists)
	assertEqual(t, weeks[0].TopArtists(3), []ArtistRank{
		{ArtistID: "a1", Counts: Counts{Plays: 1, DurationMS: 2}},
		{ArtistID: "A1", Counts: Counts{Plays: 1, DurationMS: 1}},
		{ArtistID: "Z1", Counts: Counts{Plays: 1, DurationMS: 3}},
	})
	for _, limit := range []int{0, -1} {
		assertEqual(t, weeks[0].TopArtists(limit), nil)
	}
}

func TestSessionOverlapUsesImmediatelyPrecedingEnd(t *testing.T) {
	listens := []Listen{
		{PlayedAt: time.Unix(0, 0), DurationMS: 60 * 60_000},
		{PlayedAt: time.Unix(10*60, 0), DurationMS: 2 * 60_000},
		{PlayedAt: time.Unix(25*60, 0), DurationMS: 2 * 60_000},
	}
	want := []Session{
		{Listens: listens[:2], ElapsedMS: 12 * 60_000},
		{Listens: listens[2:], ElapsedMS: 2 * 60_000},
	}
	assertEqual(t, LongestSessions(listens, 10*time.Minute, 5), want)
	ranking := NewSessionRanking(10*time.Minute, 5)
	for _, listen := range listens {
		ranking.Add(listen)
	}
	assertEqual(t, ranking.Finish(), []SessionSummary{
		{Start: listens[0].PlayedAt, ElapsedMS: 12 * 60_000, Counts: Counts{Plays: 2, DurationMS: 62 * 60_000}},
		{Start: listens[2].PlayedAt, ElapsedMS: 2 * 60_000, Counts: Counts{Plays: 1, DurationMS: 2 * 60_000}},
	})
}

func TestLongestSessionsCutoff(t *testing.T) {
	listens := []Listen{
		{PlayedAt: time.Unix(0, 0), DurationMS: 1},
		{PlayedAt: time.Unix(1, 0), DurationMS: 5},
		{PlayedAt: time.Unix(2, 0), DurationMS: 5},
		{PlayedAt: time.Unix(3, 0), DurationMS: 10},
		{PlayedAt: time.Unix(4, 0), DurationMS: 5},
	}
	want := []Session{
		{Listens: []Listen{listens[3]}, ElapsedMS: 10},
		{Listens: []Listen{listens[1]}, ElapsedMS: 5},
	}
	got := LongestSessions(listens, 0, 2)
	assertEqual(t, got, want)
	assertEqual(t, LongestSessionsSeq(slices.Values(listens), 0, 2), want)
	ranking := NewSessionRanking(0, 2)
	for _, listen := range listens {
		ranking.Add(listen)
	}
	assertEqual(t, ranking.Finish(), []SessionSummary{
		{Start: listens[3].PlayedAt, ElapsedMS: 10, Counts: Counts{Plays: 1, DurationMS: 10}},
		{Start: listens[1].PlayedAt, ElapsedMS: 5, Counts: Counts{Plays: 1, DurationMS: 5}},
	})
	listens[3].DurationMS++
	assertEqual(t, got, want)

	for _, limit := range []int{0, -1} {
		assertEqual(t, LongestSessions(listens, 0, limit), nil)
		assertEqual(t, LongestSessionsSeq(func(func(Listen) bool) {
			t.Fatal("consumed input with a nonpositive limit")
		}, 0, limit), nil)
	}
}

func TestRankCollaborative(t *testing.T) {
	totals := map[string]int64{"one": 8, "two": 4, "outsider": 1}
	counts := []UserItemPlays{
		{UserID: "one", ItemID: "solo", Plays: 4},
		{UserID: "one", ItemID: "solo", Plays: 2},
		{UserID: "one", ItemID: "shared", Plays: 1},
		{UserID: "two", ItemID: "shared", Plays: 1},
		{UserID: "two", ItemID: "also", Plays: 1},
		{UserID: "outsider", ItemID: "ignore", Plays: 1},
	}
	average := RankCollaborative([]string{"one", "two", "one"}, totals, counts, CollaborativeAverage, 1)
	assertEqual(t, average, []CollaborativeRank{
		{ItemID: "solo", Users: map[string]UserShare{"one": {Plays: 6, Share: 0.75}, "two": {}}, Average: 0.375},
	})
	minimum := RankCollaborative([]string{"one", "two"}, totals, counts, CollaborativeMinimum, 1)
	assertEqual(t, minimum, []CollaborativeRank{
		{ItemID: "shared", Users: map[string]UserShare{"one": {Plays: 1, Share: 0.125}, "two": {Plays: 1, Share: 0.25}}, Average: 0.1875, Minimum: 0.125},
	})
	inactive := RankCollaborative([]string{"one", "two", "inactive"}, totals, counts, CollaborativeMinimum, 3)
	assertEqual(t, len(inactive), 3)
	for i, id := range []string{"also", "shared", "solo"} {
		assertEqual(t, inactive[i].ItemID, id)
		assertEqual(t, inactive[i].Minimum, 0.0)
		assertEqual(t, inactive[i].Users["inactive"], UserShare{})
	}
	assertEqual(t, inactive[2].Average, 0.25)
}

func TestCountShared(t *testing.T) {
	counts := []UserItemPlays{
		{UserID: "one", ItemID: "both", Plays: 2},
		{UserID: "two", ItemID: "both", Plays: 1},
		{UserID: "one", ItemID: "both", Plays: 1},
		{UserID: "one", ItemID: "solo", Plays: 3},
		{UserID: "one", ItemID: "", Plays: 1},
		{UserID: "two", ItemID: "", Plays: 1},
		{UserID: "one", ItemID: "skipped", Plays: 1},
		{UserID: "two", ItemID: "skipped", Plays: 0},
		{UserID: "outsider", ItemID: "solo", Plays: 1},
	}
	assertEqual(t, CountShared([]string{"one", "two", "one"}, counts), 1)
	assertEqual(t, CountShared([]string{"one"}, counts), 3)
	assertEqual(t, CountShared([]string{"one", "two", "inactive"}, counts), 0)
	assertEqual(t, CountShared(nil, counts), 0)
}

func TestRankCollaborativeAverageTie(t *testing.T) {
	ranks := RankCollaborative([]string{"u"}, map[string]int64{"u": 3}, []UserItemPlays{
		{UserID: "u", ItemID: "a1", Plays: 1},
		{UserID: "u", ItemID: "A1", Plays: 1},
		{UserID: "u", ItemID: "", Plays: 1},
	}, CollaborativeAverage, 2)
	if len(ranks) != 2 {
		t.Fatalf("got %d ranks, want 2", len(ranks))
	}
	assertEqual(t, ranks[0].ItemID, "")
	assertEqual(t, ranks[1].ItemID, "A1")
}

func TestDiscoveriesUsesVisibleHistoryAndOpenRange(t *testing.T) {
	at := func(day int) time.Time { return time.Date(2024, time.June, day, 0, 0, 0, 0, time.UTC) }
	history := []Listen{
		{PlayedAt: at(4), TrackID: "z", PrimaryArtistID: "new"},
		{PlayedAt: at(5), TrackID: "old-song", PrimaryArtistID: "old"},
		{PlayedAt: at(2), TrackID: "old-song", PrimaryArtistID: "old"},
		{PlayedAt: at(4), TrackID: "a", PrimaryArtistID: "new"},
		{PlayedAt: at(3), TrackID: "start-song", PrimaryArtistID: "already"},
		{PlayedAt: at(5), TrackID: "another", PrimaryArtistID: "already"},
		{PlayedAt: at(4), TrackID: "other-song", PrimaryArtistID: "other"},
		{PlayedAt: at(6), TrackID: "end-song", PrimaryArtistID: "excluded"},
		{PlayedAt: at(7), TrackID: "future", PrimaryArtistID: "excluded"},
	}
	want := DiscoverySummary{
		NewTracks:  4,
		NewArtists: 2,
		TopArtists: []DiscoveredArtist{{ArtistID: "new", FirstPlayed: at(4), FirstTrackID: "a", Plays: 2}},
	}
	assertEqual(t, Discoveries(history, at(3), at(6), 1), want)
	assertEqual(t, DiscoveriesSeq(slices.Values(history), at(3), at(6), 1), want)

	history = append(history,
		Listen{PlayedAt: at(4), TrackID: "unknown-artist"},
		Listen{PlayedAt: at(5), TrackID: "unknown-artist"},
	)
	assertEqual(t, Discoveries(history, at(3), at(6), 1), DiscoverySummary{
		NewTracks:  5,
		NewArtists: 3,
		TopArtists: []DiscoveredArtist{{ArtistID: "", FirstPlayed: at(4), FirstTrackID: "unknown-artist", Plays: 2}},
	})
	for _, limit := range []int{0, -1} {
		assertEqual(t, Discoveries(history, at(3), at(6), limit), DiscoverySummary{NewTracks: 5, NewArtists: 3})
	}
}

func TestSummarizeTaste(t *testing.T) {
	rows := []TasteRow{
		{TrackID: "a", PlayedYear: 2026, ReleaseDate: "2025-02-03", AlbumType: "album", Explicit: true, TrackDurationMS: new(int64(119_999)), Counts: Counts{Plays: 2, DurationMS: 20}},
		{TrackID: "a", PlayedYear: 2025, ReleaseDate: "2025", AlbumType: "single", Explicit: true, TrackDurationMS: new(int64(119_999)), Counts: Counts{Plays: 1, DurationMS: 10}},
		{TrackID: "b", PlayedYear: 2024, ReleaseDate: "2025-04", AlbumType: "album", TrackDurationMS: new(int64(120_000)), Counts: Counts{Plays: 3, DurationMS: 30}},
		{TrackID: "c", PlayedYear: 2026, ReleaseDate: "2016", AlbumType: "compilation", TrackDurationMS: new(int64(180_000)), Counts: Counts{Plays: 1, DurationMS: 10}},
		{TrackID: "d", PlayedYear: 2025, ReleaseDate: "2016", TrackDurationMS: new(int64(240_000)), Counts: Counts{Plays: 1, DurationMS: 10}},
		{TrackID: "e", PlayedYear: 2026, ReleaseDate: "2024", TrackDurationMS: new(int64(300_000)), Counts: Counts{Plays: 4, DurationMS: 40}},
		{TrackID: "f", PlayedYear: 2026, ReleaseDate: "1900", Counts: Counts{Plays: 10, DurationMS: 100}},
		{TrackID: "g", PlayedYear: 2026, Counts: Counts{Plays: 1, DurationMS: 10}},
	}
	got := SummarizeTaste(rows)
	assertEqual(t, got, Taste{
		Years: []ReleaseYear{
			{Year: 2016, Counts: Counts{Plays: 2, DurationMS: 20}, TopTrackID: "c", TopPlays: 1},
			{Year: 2024, Counts: Counts{Plays: 4, DurationMS: 40}, TopTrackID: "e", TopPlays: 4},
			{Year: 2025, Counts: Counts{Plays: 6, DurationMS: 60}, TopTrackID: "a", TopPlays: 3},
		},
		AlbumTypes: map[string]int64{"album": 5, "single": 1, "compilation": 1, "unknown": 16},
		Explicit:   3,
		Clean:      20,
		Fresh:      3,
		Nostalgic:  1,
		Lengths:    [5]int64{3, 3, 1, 1, 4},
	})
	median, ok := MedianReleaseYear(got.Years)
	assertEqual(t, median, 2024)
	assertEqual(t, ok, true)
	assertEqual(t, MusicalAge(median, 2026), 19)
	assertEqual(t, MusicalAge(median, 2023), 17)
	_, ok = MedianReleaseYear(nil)
	assertEqual(t, ok, false)
}
