package storedb

import (
	"context"
	"database/sql"
)

const streamVisibleStatsListens = `
SELECT played_at_ms, duration_ms, track_id, album_id, primary_artist_id
FROM listens INDEXED BY listens_visible_history
WHERE user_id = ? AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE
  AND played_at_ms BETWEEN ? AND ?
ORDER BY played_at_ms, id`

type StatsListenRow struct {
	PlayedAtMS      int64
	DurationMS      int64
	TrackID         int64
	AlbumID         sql.NullInt64
	PrimaryArtistID sql.NullInt64
}

// StreamVisibleStatsListens holds one cursor for one pass, closing it on early
// termination or error. sqlc's :many methods return eagerly loaded slices.
func (q *Queries) StreamVisibleStatsListens(ctx context.Context, userID, firstMS, lastMS int64, yield func(StatsListenRow) bool) error {
	rows, err := q.db.QueryContext(ctx, streamVisibleStatsListens, userID, firstMS, lastMS)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var row StatsListenRow
		if err := rows.Scan(&row.PlayedAtMS, &row.DurationMS, &row.TrackID, &row.AlbumID, &row.PrimaryArtistID); err != nil {
			return err
		}
		if !yield(row) {
			return rows.Close()
		}
	}
	return rows.Err()
}
