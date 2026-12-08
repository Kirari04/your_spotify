package listeningstory

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type StoryResult struct {
	Forgotten ForgottenResult
	Loyal     LoyalResult
	Eras      ErasResult
	Hooks     []ListedPhase
	Years     []YearHooks
}

// Story builds the favorites, eras and hooks from the same visible history.
func (r *Repository) Story(ctx context.Context, opts Options, forgottenDays, limit int) (StoryResult, error) {
	if forgottenDays <= 0 || forgottenDays > 36500 || limit <= 0 {
		return StoryResult{}, ErrInvalidQuery
	}
	var out StoryResult
	err := r.read(ctx, opts, func(q *storedb.Queries, c calendar) error {
		tracks, artists := make(map[int64]*monthlyItem), make(map[int64]*monthlyItem)
		totals := make(map[Month]int64)
		var first, last Month
		hooks, err := OnSnapshot(q).listPhasesAndObserve(ctx, opts, time.Time{}, time.Time{}, false, true, func(at, track int64, artist sql.NullInt64) {
			local := time.UnixMilli(at).In(c.loc)
			month := DateMonth(local.Year(), local.Month())
			if len(totals) == 0 {
				first, last = month, month
			}
			first, last = min(first, month), max(last, month)
			totals[month]++
			addMonthly(tracks, track, month, at)
			if artist.Valid {
				addMonthly(artists, artist.Int64, month, at)
			}
		})
		if err != nil {
			return err
		}
		trackItems, err := monthlySpotifyIDs(ctx, q, "song", tracks)
		if err != nil {
			return err
		}
		artistItems, err := monthlySpotifyIDs(ctx, q, "artist", artists)
		if err != nil {
			return err
		}
		cutoff := c.now.Add(-time.Duration(forgottenDays) * 24 * time.Hour)
		out.Forgotten = ForgottenResult{forgot(trackItems, cutoff, limit), forgot(artistItems, cutoff, limit)}
		out.Loyal = LoyalResult{loyal(trackItems, limit), loyal(artistItems, limit)}
		out.Hooks, out.Years = hooks[:min(limit, len(hooks))], hooksPerYear(hooks, 3)

		byMonth := make(map[Month]map[string]int64)
		for id, item := range artistItems {
			for month, plays := range item.months {
				if byMonth[month] == nil {
					byMonth[month] = make(map[string]int64)
				}
				byMonth[month][id] = plays
			}
		}
		out.Eras, err = erasOf(ctx, q, opts.UserID, c.loc, first, last, totals, byMonth)
		return err
	})
	return out, err
}

func monthlySpotifyIDs(ctx context.Context, q *storedb.Queries, kind string, items map[int64]*monthlyItem) (map[string]*monthlyItem, error) {
	ids, err := q.StatsSpotifyIDs(ctx, kind, slices.Collect(maps.Keys(items)))
	if err != nil {
		return nil, err
	}
	result := make(map[string]*monthlyItem, len(ids))
	for key, id := range ids {
		result[id] = items[key]
	}
	return result, nil
}
