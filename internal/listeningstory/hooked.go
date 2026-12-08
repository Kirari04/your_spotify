package listeningstory

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type ListedPhase struct {
	Phase
	ID        string
	KnownDays int
	YearLater *bool
}

// HookedSongs selects phases by their start date, after finding them over the
// whole visible history. Pass zero for an open start or end.
func (r *Repository) HookedSongs(ctx context.Context, opts Options, start, end time.Time, limit int, hooksOnly bool) ([]ListedPhase, error) {
	return r.hooked(ctx, opts, start, end, limit, false, hooksOnly)
}

func (r *Repository) HookedArtists(ctx context.Context, opts Options, start, end time.Time, limit int) ([]ListedPhase, error) {
	return r.hooked(ctx, opts, start, end, limit, true, false)
}

func (r *Repository) hooked(ctx context.Context, opts Options, start, end time.Time, limit int, artist, hooksOnly bool) ([]ListedPhase, error) {
	if limit <= 0 {
		return nil, ErrInvalidQuery
	}
	phases, err := r.listPhases(ctx, opts, start, end, artist, hooksOnly)
	return phases[:min(limit, len(phases))], err
}

type SummaryStep string

const (
	ByMonth SummaryStep = "month"
	ByYear  SummaryStep = "year"
)

type HookStep struct {
	Year        int
	Month       time.Month // Zero when grouped by year.
	NewFinds    int
	ClickedLate int
	CameBack    int
}

type HookSummary struct {
	Hooks        int // Includes the listed comebacks.
	Comebacks    int
	ClickedLate  int
	AverageWeeks *float64
	YearLater    struct{ Kept, Counted int }
	PerStep      []HookStep
}

func (r *Repository) HookSummary(ctx context.Context, opts Options, start, end time.Time, step SummaryStep) (HookSummary, error) {
	if step != ByMonth && step != ByYear {
		return HookSummary{}, ErrInvalidQuery
	}
	phases, err := r.listPhases(ctx, opts, start, end, false, false)
	if err != nil {
		return HookSummary{}, err
	}
	return summarizeHooks(phases, step), nil
}

func summarizeHooks(phases []ListedPhase, step SummaryStep) HookSummary {
	out := HookSummary{Hooks: len(phases)}
	var weeks int
	buckets := make(map[Month]HookStep)
	for _, phase := range phases {
		year, month, _ := phase.Start.Date()
		key := DateMonth(year, month)
		if step == ByYear {
			key = DateMonth(year, time.January)
			month = 0
		}
		row := buckets[key]
		row.Year, row.Month = year, month
		weeks += phase.Weeks
		switch {
		case phase.Kind == Comeback:
			out.Comebacks++
			row.CameBack++
		case phase.KnownDays >= lateDays:
			out.ClickedLate++
			row.ClickedLate++
		default:
			row.NewFinds++
		}
		if phase.Kind == Hook && phase.YearLater != nil {
			out.YearLater.Counted++
			if *phase.YearLater {
				out.YearLater.Kept++
			}
		}
		buckets[key] = row
	}
	if len(phases) > 0 {
		average := float64(weeks) / float64(len(phases))
		out.AverageWeeks = &average
	}
	for _, key := range slices.Sorted(maps.Keys(buckets)) {
		out.PerStep = append(out.PerStep, buckets[key])
	}
	return out
}

type YearHooks struct {
	Year  int
	Hooks []ListedPhase
}

// HooksPerYear returns the strongest original song hooks of each year,
// newest year first.
func (r *Repository) HooksPerYear(ctx context.Context, opts Options, limit int) ([]YearHooks, error) {
	if limit <= 0 {
		return nil, ErrInvalidQuery
	}
	phases, err := r.listPhases(ctx, opts, time.Time{}, time.Time{}, false, true)
	if err != nil {
		return nil, err
	}
	return hooksPerYear(phases, limit), nil
}

func hooksPerYear(phases []ListedPhase, limit int) []YearHooks {
	years := make(map[int][]ListedPhase)
	for _, phase := range phases {
		year, _, _ := phase.Start.Date()
		if len(years[year]) < limit {
			years[year] = append(years[year], phase)
		}
	}
	var out []YearHooks
	for _, year := range slices.SortedFunc(maps.Keys(years), func(a, b int) int { return cmp.Compare(b, a) }) {
		out = append(out, YearHooks{year, years[year]})
	}
	return out
}

func (r *Repository) listPhases(ctx context.Context, opts Options, start, end time.Time, artist, hooksOnly bool) ([]ListedPhase, error) {
	if !start.IsZero() && !end.IsZero() && !start.Before(end) {
		return nil, ErrInvalidQuery
	}
	var out []ListedPhase
	err := r.read(ctx, opts, func(q *storedb.Queries, c calendar) error {
		today := stats.LocalDay(c.now, c.loc)
		first, last := stats.PeriodDays(start, end, c.loc)
		items, all, err := phaseItems(ctx, q, opts.UserID, c.loc, artist)
		if err != nil {
			return err
		}
		listening := ListeningOf(all, today, c.weekStart)
		for id, item := range items {
			if err := ctx.Err(); err != nil {
				return err
			}
			if item.total < phasePlays {
				continue
			}

			var phases *ItemPhases
			if artist {
				phases = FindDives(item.sortedDays(), listening, today, c.weekStart)
			} else {
				phases = FindPhases(item.sortedDays(), today, c.weekStart)
			}
			for _, phase := range phases.Phases {
				if phase.Kind == Again || (hooksOnly && phase.Kind != Hook) {
					continue
				}
				if (!start.IsZero() && phase.Start < first) || (!end.IsZero() && phase.Start > last) {
					continue
				}
				out = append(out, ListedPhase{phase, id, phases.KnownDays, phases.YearLater})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b ListedPhase) int {
		return cmp.Or(cmp.Compare(b.Plays, a.Plays), cmp.Compare(a.Start, b.Start), compareIDs(a.ID, b.ID))
	})
	return out, nil
}

type dailyItem struct {
	days  []DayPlays
	total int64
}

func (item *dailyItem) add(day stats.Day) {
	item.total++
	if i := len(item.days) - 1; i >= 0 && item.days[i].Day == day {
		item.days[i].Plays++
	} else {
		item.days = append(item.days, DayPlays{day, 1})
	}
}

func (item *dailyItem) sortedDays() []DayPlays {
	// Some historical timezone transitions can move the clock backwards
	// across midnight. A UTC-sorted cursor may then revisit a civil date.
	slices.SortFunc(item.days, func(a, b DayPlays) int { return cmp.Compare(a.Day, b.Day) })
	return item.days
}

func phaseItems(ctx context.Context, q *storedb.Queries, userID int64, loc *time.Location, artist bool) (map[string]*dailyItem, []DayPlays, error) {
	items := make(map[string]*dailyItem)
	add := func(at int64, id string) {
		if items[id] == nil {
			items[id] = new(dailyItem)
		}
		items[id].add(stats.LocalDay(time.UnixMilli(at), loc))
	}
	if !artist {
		err := q.StreamStoryListens(ctx, userID, math.MinInt64, math.MaxInt64, func(row storedb.StoryListenRow) {
			add(row.PlayedAtMS, row.TrackID)
		})
		return items, nil, err
	}

	all, err := visibleDays(ctx, q, userID, loc)
	if err != nil {
		return nil, nil, err
	}
	err = q.StreamStoryArtistCredits(ctx, userID, add)
	return items, all, err
}

func visibleDays(ctx context.Context, q *storedb.Queries, userID int64, loc *time.Location) ([]DayPlays, error) {
	var all dailyItem
	err := q.StreamVisibleStatsListens(ctx, userID, math.MinInt64, math.MaxInt64, func(row storedb.StatsListenRow) bool {
		all.add(stats.LocalDay(time.UnixMilli(row.PlayedAtMS), loc))
		return true
	})
	return all.days, err
}

func (r *Repository) SongPhases(ctx context.Context, opts Options, spotifyID string) (*ItemPhases, error) {
	return r.itemPhases(ctx, opts, spotifyID, false)
}

func (r *Repository) ArtistPhases(ctx context.Context, opts Options, spotifyID string) (*ItemPhases, error) {
	return r.itemPhases(ctx, opts, spotifyID, true)
}

func (r *Repository) itemPhases(ctx context.Context, opts Options, spotifyID string, artist bool) (*ItemPhases, error) {
	if spotifyID == "" {
		return nil, ErrInvalidQuery
	}
	var out *ItemPhases
	err := r.read(ctx, opts, func(q *storedb.Queries, c calendar) error {
		id, err := phaseItemID(ctx, q, spotifyID, artist)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		today := stats.LocalDay(c.now, c.loc)
		var item dailyItem
		err = q.StreamStoryItemDates(ctx, opts.UserID, id, artist, func(at int64) {
			item.add(stats.LocalDay(time.UnixMilli(at), c.loc))
		})
		if err != nil || len(item.days) == 0 {
			return err
		}
		if !artist {
			out = FindPhases(item.sortedDays(), today, c.weekStart)
			return nil
		}
		all, err := visibleDays(ctx, q, opts.UserID, c.loc)
		if err != nil {
			return err
		}
		out = FindDives(item.sortedDays(), ListeningOf(all, today, c.weekStart), today, c.weekStart)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func phaseItemID(ctx context.Context, q *storedb.Queries, spotifyID string, artist bool) (int64, error) {
	if artist {
		item, err := q.GetArtistBySpotifyID(ctx, spotifyID)
		return item.ID, err
	}
	item, err := q.GetTrackBySpotifyID(ctx, spotifyID)
	if item.MergedInto.Valid {
		return item.MergedInto.Int64, err
	}
	return item.ID, err
}

// StoryHooks computes the strongest original hooks overall and per year.
func (r *Repository) StoryHooks(ctx context.Context, opts Options, limit int) ([]ListedPhase, []YearHooks, error) {
	if limit <= 0 {
		return nil, nil, ErrInvalidQuery
	}
	phases, err := r.listPhases(ctx, opts, time.Time{}, time.Time{}, false, true)
	if err != nil {
		return nil, nil, err
	}
	return phases[:min(limit, len(phases))], hooksPerYear(phases, 3), nil
}

// HooksAndSummary reuses a single song-phase pass for the ranked and aggregate views.
func (r *Repository) HooksAndSummary(ctx context.Context, opts Options, start, end time.Time, step SummaryStep, limit int) ([]ListedPhase, HookSummary, error) {
	if limit <= 0 || (step != ByMonth && step != ByYear) {
		return nil, HookSummary{}, ErrInvalidQuery
	}
	phases, err := r.listPhases(ctx, opts, start, end, false, false)
	if err != nil {
		return nil, HookSummary{}, err
	}
	return phases[:min(limit, len(phases))], summarizeHooks(phases, step), nil
}
