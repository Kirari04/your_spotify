package storedb

import (
	"context"
	"database/sql"
)

const streamVisibleStatsListens = `
SELECT played_at_ms, duration_ms, track_id, album_id, primary_artist_id
FROM listens
WHERE user_id = ? AND removed = FALSE AND artist_blacklisted = FALSE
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

const streamStatsDetailListens = `
SELECT played_at_ms, duration_ms
FROM listens
WHERE user_id = ?1 AND removed = FALSE
  AND played_at_ms BETWEEN ?2 AND ?3
  AND track_id BETWEEN ?4 AND ?5
  AND (?6 <> 'album' OR album_id = ?7)
  AND (?6 <> 'artist' OR EXISTS (
      SELECT 1 FROM listen_artists
      WHERE listen_artists.listen_id = listens.id AND listen_artists.artist_id = ?7
  ))`

// StreamStatsDetailListens uses the same account, period, and visibility as
// GetStatsDetailCounts so calendar buckets and detail totals always agree.
func (q *Queries) StreamStatsDetailListens(ctx context.Context, arg GetStatsDetailCountsParams, yield func(playedAtMS, durationMS int64)) error {
	rows, err := q.db.QueryContext(ctx, streamStatsDetailListens, arg.UserID, arg.FirstMS, arg.LastMS,
		arg.FirstTrackID, arg.LastTrackID, arg.Kind, arg.ItemID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var playedAtMS, durationMS int64
		if err := rows.Scan(&playedAtMS, &durationMS); err != nil {
			return err
		}
		yield(playedAtMS, durationMS)
	}
	return rows.Err()
}
