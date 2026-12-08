package stats

import (
	"iter"
	"maps"
	"slices"
	"strconv"
)

// TasteRow is the aggregate for a canonical track, recorded album, and local
// play year. ReleaseDate and AlbumType are from the recorded album. Explicit
// and TrackDurationMS are catalog properties of the canonical track.
type TasteRow struct {
	TrackID         string
	PlayedYear      int
	ReleaseDate     string
	AlbumType       string
	Explicit        bool
	TrackDurationMS *int64 // Nil when missing.
	Counts
}

type ReleaseYear struct {
	Year int
	Counts
	TopTrackID string
	TopPlays   int64
}

type Taste struct {
	Years      []ReleaseYear
	AlbumTypes map[string]int64
	Explicit   int64
	Clean      int64
	Fresh      int64    // Released zero or one calendar years before the play.
	Nostalgic  int64    // Released at least ten calendar years before the play.
	Lengths    [5]int64 // Under 2, 2–3, 3–4, 4–5, and at least 5 minutes.
}

// SummarizeTaste combines track aggregates and returns release years in
// ascending order. Equal top-track play counts use the lower track ID.
func SummarizeTaste(rows []TasteRow) Taste {
	result, _ := SummarizeTasteSteps(func(yield func(Day, TasteRow) bool) {
		for _, row := range rows {
			if !yield(0, row) {
				return
			}
		}
	})
	return result
}

// SummarizeTasteSteps accumulates the overall taste and per-step release-year
// counts in one pass. Only the overall summary needs a top track per year.
func SummarizeTasteSteps(rows iter.Seq2[Day, TasteRow]) (Taste, map[Day][]ReleaseYear) {
	type yearGroup struct {
		Counts
		tracks map[string]int64
	}
	years := make(map[int]yearGroup)
	result := Taste{AlbumTypes: make(map[string]int64)}
	steps := make(map[Day]map[int]Counts)
	for day, row := range rows {
		if steps[day] == nil {
			steps[day] = make(map[int]Counts)
		}
		if year := releaseYear(row.ReleaseDate); year > 1900 {
			age := row.PlayedYear - year
			if age == 0 || age == 1 {
				result.Fresh += row.Plays
			} else if age >= 10 {
				result.Nostalgic += row.Plays
			}
			group := years[year]
			if group.tracks == nil {
				group.tracks = make(map[string]int64)
			}
			group.Counts = group.Counts.add(row.Counts)
			group.tracks[row.TrackID] += row.Plays
			years[year] = group
			steps[day][year] = steps[day][year].add(row.Counts)
		}

		albumType := row.AlbumType
		if albumType == "" {
			albumType = "unknown"
		}
		result.AlbumTypes[albumType] += row.Plays
		if row.Explicit {
			result.Explicit += row.Plays
		} else {
			result.Clean += row.Plays
		}
		if row.TrackDurationMS != nil {
			minutes := *row.TrackDurationMS / 60_000
			bucket := min(max(minutes-1, 0), int64(len(result.Lengths)-1))
			result.Lengths[bucket] += row.Plays
		}
	}

	for _, year := range slices.Sorted(maps.Keys(years)) {
		group := years[year]
		out := ReleaseYear{Year: year, Counts: group.Counts, TopPlays: -1}
		for id, plays := range group.tracks {
			if plays > out.TopPlays || (plays == out.TopPlays && id < out.TopTrackID) {
				out.TopTrackID = id
				out.TopPlays = plays
			}
		}
		result.Years = append(result.Years, out)
	}
	byDay := make(map[Day][]ReleaseYear, len(steps))
	for day, counts := range steps {
		list := make([]ReleaseYear, 0, len(counts))
		for _, year := range slices.Sorted(maps.Keys(counts)) {
			list = append(list, ReleaseYear{Year: year, Counts: counts[year]})
		}
		byDay[day] = list
	}
	return result, byDay
}

func releaseYear(date string) int {
	year, _ := strconv.Atoi(date[:min(4, len(date))])
	return year
}

// MedianReleaseYear returns the play-weighted median of ascending release
// years, preferring the earlier year when exactly half the plays precede a gap.
func MedianReleaseYear(years []ReleaseYear) (int, bool) {
	var total int64
	for _, year := range years {
		total += year.Plays
	}
	if total == 0 {
		return 0, false
	}
	remaining := total/2 + total%2
	for _, year := range years {
		remaining -= year.Plays
		if remaining <= 0 {
			return year.Year, true
		}
	}
	return 0, false
}

// MusicalAge estimates the age in the given year of someone who was 17 in medianYear.
func MusicalAge(medianYear, year int) int {
	return max(17, year-medianYear+17)
}
