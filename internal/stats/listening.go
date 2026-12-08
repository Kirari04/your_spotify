package stats

import (
	"maps"
	"slices"
	"time"
)

type DailyListening struct {
	Day Day
	Counts
}

type HeatmapCell struct {
	Weekday int // ISO weekday, Monday = 1 through Sunday = 7.
	Hour    int // Local wall-clock hour, 0 through 23.
	Counts
}

type Streak struct {
	Start Day
	End   Day
	Days  int
}

type Streaks struct {
	Longest *Streak
	Current int
}

// ComputeStreaks takes unique dates in ascending order. The first longest run
// wins ties, and a run ending yesterday still counts as current.
func ComputeStreaks(days []Day, today Day) Streaks {
	if len(days) == 0 {
		return Streaks{}
	}

	start := 0
	var longest Streak
	for i, day := range days {
		if i > 0 && day != days[i-1]+1 {
			start = i
		}
		if length := i - start + 1; length > longest.Days {
			longest = Streak{Start: days[start], End: day, Days: length}
		}
	}
	result := Streaks{Longest: &longest}
	if last := days[len(days)-1]; last == today || last == today-1 {
		result.Current = len(days) - start
	}
	return result
}

type ListeningOverview struct {
	Counts
	DistinctTracks  int
	DistinctAlbums  int
	DistinctArtists int
	Days            []DailyListening
	BusiestDay      *DailyListening
	Heatmap         []HeatmapCell
	Streaks         Streaks
	Clump           float64 // Plays per listened hour, weighted by plays.
}

// SummarizeListening builds the overview and calendar from one period's
// listens. For the legacy current streak, pass the earlier of the period's
// end and the current time as asOf. A repeated local hour is one bucket.
func SummarizeListening(listens []Listen, loc *time.Location, asOf time.Time) ListeningOverview {
	type localHour struct {
		day  Day
		hour int
	}
	days := make(map[Day]Counts)
	hours := make(map[localHour]int64)
	tracks := make(map[string]struct{})
	albums := make(map[string]struct{})
	artists := make(map[string]struct{})
	var heatmap [7][24]Counts
	var result ListeningOverview
	for _, listen := range listens {
		local := listen.PlayedAt.In(loc)
		day, hour := DateDay(local.Date()), local.Hour()
		weekday := (int(local.Weekday()) + 6) % 7
		counts := listen.counts()
		days[day] = days[day].add(counts)
		hours[localHour{day, hour}]++
		heatmap[weekday][hour] = heatmap[weekday][hour].add(counts)
		result.Counts = result.Counts.add(counts)
		tracks[listen.TrackID] = struct{}{}
		albums[listen.AlbumID] = struct{}{}
		artists[listen.PrimaryArtistID] = struct{}{}
	}

	result.DistinctTracks = len(tracks)
	result.DistinctAlbums = len(albums)
	result.DistinctArtists = len(artists)
	dates := slices.Sorted(maps.Keys(days))
	for _, day := range dates {
		row := DailyListening{Day: day, Counts: days[day]}
		result.Days = append(result.Days, row)
		if result.BusiestDay == nil || row.DurationMS > result.BusiestDay.DurationMS {
			result.BusiestDay = &row
		}
	}
	result.Streaks = ComputeStreaks(dates, LocalDay(asOf, loc))
	for weekday, day := range heatmap {
		for hour, counts := range day {
			if counts.Plays > 0 {
				result.Heatmap = append(result.Heatmap, HeatmapCell{Weekday: weekday + 1, Hour: hour, Counts: counts})
			}
		}
	}

	result.Clump = 1
	if result.Plays > 0 {
		var squares int64
		for _, plays := range hours {
			squares += plays * plays
		}
		result.Clump = float64(squares) / float64(result.Plays)
	}
	return result
}
