package listeningstory

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type Anniversary struct {
	Day        stats.Day
	Plays      int64
	TrackID    string
	TrackPlays int64
}

type OnThisDayResult struct {
	Today stats.Day
	Years []Anniversary
}

// OnThisDay finds earlier occurrences of today's local month and day. A
// favourite tied on plays is the song heard earliest on that date.
func (r *Repository) OnThisDay(ctx context.Context, opts Options) (OnThisDayResult, error) {
	type song struct {
		plays int64
		first int64
	}
	type dateCounts struct {
		total int64
		songs map[string]song
	}
	var out OnThisDayResult
	err := r.read(ctx, opts, func(q *storedb.Queries, c calendar) error {
		out.Today = stats.LocalDay(c.now, c.loc)
		year, month, day := c.now.Date()
		dates := make(map[int]*dateCounts)
		err := q.StreamStoryListens(ctx, opts.UserID, math.MinInt64, c.now.UnixMilli(), func(row storedb.StoryListenRow) {
			y, m, d := time.UnixMilli(row.PlayedAtMS).In(c.loc).Date()
			if y >= year || m != month || d != day {
				return
			}
			if dates[y] == nil {
				dates[y] = &dateCounts{songs: make(map[string]song)}
			}
			date := dates[y]
			date.total++
			entry := date.songs[row.TrackID]
			if entry.plays == 0 {
				entry.first = row.PlayedAtMS
			}
			entry.plays++
			date.songs[row.TrackID] = entry
		})
		if err != nil {
			return err
		}
		for _, y := range slices.SortedFunc(maps.Keys(dates), func(a, b int) int { return cmp.Compare(b, a) }) {
			date := dates[y]
			var favourite string
			var best song
			for id, entry := range date.songs {
				if entry.plays > best.plays || (entry.plays == best.plays &&
					cmp.Or(cmp.Compare(entry.first, best.first), cmp.Compare(id, favourite)) < 0) {
					favourite, best = id, entry
				}
			}
			out.Years = append(out.Years, Anniversary{stats.DateDay(y, month, day), date.total, favourite, best.plays})
		}
		return nil
	})
	if err != nil {
		return OnThisDayResult{}, err
	}
	return out, nil
}

type ForgottenItem struct {
	ID        string
	Total     int64
	Last      time.Time
	Peak      Month
	PeakPlays int64
}

type ForgottenResult struct {
	Tracks  []ForgottenItem
	Artists []ForgottenItem
}

// Forgotten ranks songs and primary artists with at least ten visible plays
// and no play on or after the cutoff, measured in elapsed 24-hour days.
func (r *Repository) Forgotten(ctx context.Context, opts Options, days, limit int) (ForgottenResult, error) {
	if days <= 0 || int64(days) > math.MaxInt64/int64(24*time.Hour) || limit <= 0 {
		return ForgottenResult{}, ErrInvalidQuery
	}
	var out ForgottenResult
	err := r.read(ctx, opts, func(q *storedb.Queries, c calendar) error {
		tracks, artists, err := monthlyItems(ctx, q, opts.UserID, c.loc)
		if err != nil {
			return err
		}
		cutoff := c.now.Add(-time.Duration(days) * 24 * time.Hour)
		out.Tracks = forgot(tracks, cutoff, limit)
		out.Artists = forgot(artists, cutoff, limit)
		return nil
	})
	if err != nil {
		return ForgottenResult{}, err
	}
	return out, nil
}

type YearPlays struct {
	Year  int
	Plays int64
}

type LoyalItem struct {
	ID     string
	Months int
	Total  int64
	First  Month
	Years  []YearPlays
}

type LoyalResult struct {
	Tracks  []LoyalItem
	Artists []LoyalItem
}

// Loyal ranks songs and primary artists by the number of distinct local
// months with visible plays, then by total plays.
func (r *Repository) Loyal(ctx context.Context, opts Options, limit int) (LoyalResult, error) {
	if limit <= 0 {
		return LoyalResult{}, ErrInvalidQuery
	}
	var out LoyalResult
	err := r.read(ctx, opts, func(q *storedb.Queries, c calendar) error {
		tracks, artists, err := monthlyItems(ctx, q, opts.UserID, c.loc)
		if err != nil {
			return err
		}
		out.Tracks = loyal(tracks, limit)
		out.Artists = loyal(artists, limit)
		return nil
	})
	if err != nil {
		return LoyalResult{}, err
	}
	return out, nil
}

type monthlyItem struct {
	total  int64
	lastMS int64
	months map[Month]int64
}

func monthlyItems(ctx context.Context, q *storedb.Queries, userID int64, loc *time.Location) (tracks, artists map[string]*monthlyItem, err error) {
	tracks, artists = make(map[string]*monthlyItem), make(map[string]*monthlyItem)
	add := func(items map[string]*monthlyItem, id string, month Month, at int64) {
		if items[id] == nil {
			items[id] = &monthlyItem{months: make(map[Month]int64)}
		}
		item := items[id]
		item.total++
		item.lastMS = at
		item.months[month]++
	}
	err = q.StreamStoryListens(ctx, userID, math.MinInt64, math.MaxInt64, func(row storedb.StoryListenRow) {
		date := time.UnixMilli(row.PlayedAtMS).In(loc)
		month := DateMonth(date.Year(), date.Month())
		add(tracks, row.TrackID, month, row.PlayedAtMS)
		add(artists, row.ArtistID, month, row.PlayedAtMS)
	})
	return
}

func forgot(items map[string]*monthlyItem, cutoff time.Time, limit int) []ForgottenItem {
	var out []ForgottenItem
	for id, item := range items {
		last := time.UnixMilli(item.lastMS).UTC()
		if item.total < 10 || !last.Before(cutoff) {
			continue
		}
		var peak Month
		var peakPlays int64
		for month, plays := range item.months {
			if plays > peakPlays || (plays == peakPlays && month < peak) {
				peak, peakPlays = month, plays
			}
		}
		out = append(out, ForgottenItem{id, item.total, last, peak, peakPlays})
	}
	slices.SortFunc(out, func(a, b ForgottenItem) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.ID, b.ID))
	})
	out = out[:min(limit, len(out))]
	// As with legacy catalog enrichment, an uncredited group can use a slot
	// in the ranking but has no corresponding item to display.
	return slices.DeleteFunc(out, func(row ForgottenItem) bool { return row.ID == "" })
}

func loyal(items map[string]*monthlyItem, limit int) []LoyalItem {
	ids := slices.SortedFunc(maps.Keys(items), func(a, b string) int {
		return cmp.Or(
			cmp.Compare(len(items[b].months), len(items[a].months)),
			cmp.Compare(items[b].total, items[a].total),
			cmp.Compare(a, b),
		)
	})
	var out []LoyalItem
	for _, id := range ids[:min(limit, len(ids))] {
		if id == "" {
			continue
		}
		item := items[id]
		months := slices.Sorted(maps.Keys(item.months))
		row := LoyalItem{ID: id, Months: len(months), Total: item.total, First: months[0]}
		for _, month := range months {
			year := month.Year()
			i := len(row.Years) - 1
			if i < 0 || row.Years[i].Year != year {
				row.Years = append(row.Years, YearPlays{Year: year})
				i++
			}
			row.Years[i].Plays += item.months[month]
		}
		out = append(out, row)
	}
	return out
}
