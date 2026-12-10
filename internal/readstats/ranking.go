package readstats

import (
	"context"
	"fmt"
	"strconv"

	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type RankedItem struct {
	Item CatalogItem
	stats.Counts
	DistinctSongs int64
}

func (c *catalogReader) ranked(kind ItemKind, id, plays, duration, distinct int64) (RankedItem, error) {
	item, err := c.item(kind, id)
	return RankedItem{
		Item: item, Counts: stats.Counts{Plays: plays, DurationMS: duration}, DistinctSongs: distinct,
	}, err
}

type TopQuery struct {
	Scope
	Kind   ItemKind
	Metric Metric
	Limit  int
	Offset int
}

type TopPage struct {
	Totals stats.Counts
	Items  []RankedItem
}

// Top ranks visible plays by canonical song, recorded album, or recorded
// artist. Each distinct artist credited on a listen, and its recorded primary
// artist, gets the whole play, so artist plays can add up to more than the
// totals. Totals count each visible play once, including uncredited listens.
func (r *Repository) Top(ctx context.Context, query TopQuery) (TopPage, error) {
	b, err := query.Scope.bounds()
	if err != nil {
		return TopPage{}, err
	}
	if !query.Kind.valid() || (query.Metric != Plays && query.Metric != Duration) || query.Limit <= 0 || query.Offset < 0 {
		return TopPage{}, ErrInvalidQuery
	}

	var out TopPage
	err = r.readStats(ctx, func(q *storedb.Queries) error {
		rows, err := q.ListStatsTopItems(ctx, storedb.ListStatsTopItemsParams{
			UserID: query.UserID, FirstMS: b.firstMS, LastMS: b.lastMS,
			Kind: string(query.Kind), Metric: string(query.Metric), PageSize: int64(query.Limit), PageOffset: int64(query.Offset),
		})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			total, err := q.GetVisibleStatsTotals(ctx, storedb.GetVisibleStatsTotalsParams{
				UserID: query.UserID, FirstMS: b.firstMS, LastMS: b.lastMS,
			})
			if err != nil {
				return err
			}
			out.Totals = stats.Counts{Plays: total.Plays, DurationMS: total.DurationMS}
		} else {
			out.Totals = stats.Counts{Plays: rows[0].TotalPlays, DurationMS: rows[0].TotalDurationMS}
		}
		out.Items = make([]RankedItem, 0, len(rows))
		catalog := newCatalogReader(ctx, q)
		for _, row := range rows {
			item, err := catalog.ranked(query.Kind, row.ItemID, row.Plays, row.DurationMS, row.DistinctSongs)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, item)
		}
		return nil
	})
	if err != nil {
		return TopPage{}, fmt.Errorf("read top items: %w", err)
	}
	return out, nil
}

type CollaborativeQuery struct {
	// UserIDs are authorized local account IDs. Each unique ID has equal weight,
	// including accounts without plays in the period.
	UserIDs []int64
	Period  Period
	Kind    ItemKind
	Mode    stats.CollaborativeMode
	Limit   int
}

type CollaborativeItem struct {
	stats.Counts
	SpotifyID string
	Item      *CatalogItem // Nil when the ranked group has no catalog identity.
	Users     map[int64]stats.UserShare
	Average   float64
	Minimum   float64
}

type CollaborativeRanking struct {
	Items []CollaborativeItem
	// Shared counts the catalog items every selected account played,
	// including those past the limit.
	Shared int
}

// Collaborative ranks the selected accounts' shares from SQL-grouped listens.
// The sum of each account's groups is its denominator, including missing IDs.
func (r *Repository) Collaborative(ctx context.Context, query CollaborativeQuery) (CollaborativeRanking, error) {
	var out CollaborativeRanking
	b, err := query.Period.bounds()
	if err != nil {
		return out, err
	}
	if !query.Kind.valid() || (query.Mode != stats.CollaborativeAverage && query.Mode != stats.CollaborativeMinimum) || query.Limit <= 0 {
		return out, ErrInvalidQuery
	}
	selected := make(map[int64]struct{}, len(query.UserIDs))
	users := make([]string, 0, len(query.UserIDs))
	for _, userID := range query.UserIDs {
		if userID <= 0 {
			return out, ErrInvalidQuery
		}
		if _, ok := selected[userID]; !ok {
			selected[userID] = struct{}{}
			users = append(users, strconv.FormatInt(userID, 10))
		}
	}
	if len(users) == 0 {
		return out, nil
	}

	err = r.readStats(ctx, func(q *storedb.Queries) error {
		totals := make(map[string]int64, len(users))
		itemTotals := make(map[string]stats.Counts)
		var grouped []stats.UserItemPlays
		for userID := range selected {
			key := strconv.FormatInt(userID, 10)
			rows, err := q.ListStatsCollaborativeCounts(ctx, storedb.ListStatsCollaborativeCountsParams{
				Kind: string(query.Kind), UserID: userID, FirstMS: b.firstMS, LastMS: b.lastMS,
			})
			if err != nil {
				return err
			}
			for _, row := range rows {
				totals[key] += row.Plays
				total := itemTotals[row.SpotifyID]
				total.Plays += row.Plays
				total.DurationMS += row.DurationMS
				itemTotals[row.SpotifyID] = total
				grouped = append(grouped, stats.UserItemPlays{UserID: key, ItemID: row.SpotifyID, Plays: row.Plays})
			}
		}

		out.Shared = stats.CountShared(users, grouped)
		catalog := newCatalogReader(ctx, q)
		for _, rank := range stats.RankCollaborative(users, totals, grouped, query.Mode, query.Limit) {
			item := CollaborativeItem{
				Counts:    itemTotals[rank.ItemID],
				SpotifyID: rank.ItemID, Users: make(map[int64]stats.UserShare, len(users)),
				Average: rank.Average, Minimum: rank.Minimum,
			}
			for userID := range selected {
				item.Users[userID] = rank.Users[strconv.FormatInt(userID, 10)]
			}
			if rank.ItemID != "" {
				id, err := catalogID(ctx, q, query.Kind, rank.ItemID)
				if err != nil {
					return err
				}
				metadata, err := catalog.item(query.Kind, id)
				if err != nil {
					return err
				}
				item.Item = &metadata
			}
			out.Items = append(out.Items, item)
		}
		return nil
	})
	if err != nil {
		return CollaborativeRanking{}, fmt.Errorf("read collaborative stats: %w", err)
	}
	return out, nil
}
