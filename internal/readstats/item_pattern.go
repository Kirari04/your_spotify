package readstats

import (
	"context"
	"database/sql"
	"time"

	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type ListeningPattern struct {
	Weekdays [7]stats.Counts // Monday first.
	Hours    [24]stats.Counts
}

type ItemListeningPattern struct {
	Item    ListeningPattern
	Overall ListeningPattern
}

func (p *ListeningPattern) add(at time.Time, durationMS int64) {
	weekday, hour := (int(at.Weekday())+6)%7, at.Hour()
	p.Weekdays[weekday].Plays++
	p.Weekdays[weekday].DurationMS += durationMS
	p.Hours[hour].Plays++
	p.Hours[hour].DurationMS += durationMS
}

// ItemPattern compares the item's listening distribution with all listening
// between its first and last play in the selected period. Both distributions
// use the same snapshot and count artist-blacklisted and legacy-hidden plays.
func (r *Repository) ItemPattern(ctx context.Context, query DetailQuery) (*ItemListeningPattern, error) {
	b, err := query.validate()
	if err != nil {
		return nil, err
	}
	var out *ItemListeningPattern
	err = r.readStats(ctx, func(q *storedb.Queries) error {
		d, err := query.selection(ctx, q, b)
		if err != nil {
			return err
		}
		settings, err := q.GetUserSettings(ctx, query.UserID)
		if err != nil {
			return err
		}
		loc, err := ListeningTimezone(settings.Timezone.String, query.InstanceTimezone)
		if err != nil {
			return err
		}

		var item ListeningPattern
		var first, last int64
		seen := false
		err = q.StreamStatsDetailListens(ctx, d.scope(), func(at, durationMS int64) {
			if !seen {
				first, last, seen = at, at, true
			}
			first, last = min(first, at), max(last, at)
			item.add(time.UnixMilli(at).In(loc), durationMS)
		})
		if err != nil {
			return err
		}
		if !seen {
			if query.RequireHistory {
				if query.Period == (Period{}) {
					return sql.ErrNoRows
				}
				exists, err := d.hasHistory(ctx, q)
				if err != nil {
					return err
				}
				if !exists {
					return sql.ErrNoRows
				}
			}
			return nil
		}
		var overall ListeningPattern
		err = q.StreamStatsComparisonListens(ctx, query.UserID, first, last, func(at, durationMS int64) {
			overall.add(time.UnixMilli(at).In(loc), durationMS)
		})
		if err != nil {
			return err
		}
		out = &ItemListeningPattern{Item: item, Overall: overall}
		return nil
	})
	return out, err
}
