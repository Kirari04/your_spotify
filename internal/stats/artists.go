package stats

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
)

// ArtistStep holds aggregates for a day or a week starting on Day.
// The totals include listens without a primary artist.
type ArtistStep struct {
	Day Day
	Counts
	Artists map[string]Counts
}

type ArtistRank struct {
	ArtistID string
	Counts
}

// MergeDaysIntoWeeks combines daily aggregates into populated weeks in date
// order. The selected first weekday labels each week, including a partial week.
func MergeDaysIntoWeeks(days []ArtistStep, weekStartsOn time.Weekday) []ArtistStep {
	weeks := make(map[Day]ArtistStep)
	for _, day := range days {
		start := day.Day.WeekStart(weekStartsOn)
		week, ok := weeks[start]
		if !ok {
			week = ArtistStep{Day: start, Artists: make(map[string]Counts)}
		}
		week.Counts = week.Counts.add(day.Counts)
		for id, counts := range day.Artists {
			week.Artists[id] = week.Artists[id].add(counts)
		}
		weeks[start] = week
	}
	out := make([]ArtistStep, 0, len(weeks))
	for _, day := range slices.Sorted(maps.Keys(weeks)) {
		out = append(out, weeks[day])
	}
	return out
}

// TopArtists ranks a step's named artists by plays.
func (step ArtistStep) TopArtists(limit int) []ArtistRank {
	return rankArtists(step.Artists, limit)
}

// TopArtistsOfPeriod ranks artists by their combined plays across steps.
func TopArtistsOfPeriod(steps []ArtistStep, limit int) []ArtistRank {
	counts := make(map[string]Counts)
	for _, step := range steps {
		for id, artist := range step.Artists {
			counts[id] = counts[id].add(artist)
		}
	}
	return rankArtists(counts, limit)
}

func rankArtists(counts map[string]Counts, limit int) []ArtistRank {
	if limit <= 0 {
		return nil
	}
	ranks := make([]ArtistRank, 0, len(counts))
	for id, count := range counts {
		if id != "" {
			ranks = append(ranks, ArtistRank{ArtistID: id, Counts: count})
		}
	}
	slices.SortFunc(ranks, func(a, b ArtistRank) int {
		if order := cmp.Compare(b.Plays, a.Plays); order != 0 {
			return order
		}
		return compareArtistIDs(a.ArtistID, b.ArtistID)
	})
	return ranks[:min(limit, len(ranks))]
}

// For Spotify's ASCII alphanumeric IDs, the legacy localeCompare ordering
// compares letters ignoring case first, with lowercase before uppercase on ties.
func compareArtistIDs(a, b string) int {
	return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(b, a))
}
