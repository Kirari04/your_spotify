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

	var row StatsListenRow
	for rows.Next() {
		if err := rows.Scan(&row.PlayedAtMS, &row.DurationMS, &row.TrackID, &row.AlbumID, &row.PrimaryArtistID); err != nil {
			return err
		}
		if !yield(row) {
			return rows.Close()
		}
	}
	return rows.Err()
}

// StreamVisibleStoryKeys reads chronological plays without catalog joins.
func (q *Queries) StreamVisibleStoryKeys(ctx context.Context, userID, firstMS, lastMS int64, yield func(at, track int64, artist sql.NullInt64)) error {
	const query = `
SELECT played_at_ms, track_id, primary_artist_id
FROM listens INDEXED BY listens_visible_history
WHERE user_id = ? AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE
  AND played_at_ms BETWEEN ? AND ?
ORDER BY played_at_ms, id`
	rows, err := q.db.QueryContext(ctx, query, userID, firstMS, lastMS)
	if err != nil {
		return err
	}
	defer rows.Close()
	var at, track int64
	var artist sql.NullInt64
	for rows.Next() {
		if err := rows.Scan(&at, &track, &artist); err != nil {
			return err
		}
		yield(at, track, artist)
	}
	return rows.Err()
}

func (q *Queries) StreamVisiblePlayTimes(ctx context.Context, userID int64, yield func(int64)) error {
	const query = `
SELECT played_at_ms
FROM listens INDEXED BY listens_visible_history
WHERE user_id = ? AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE
ORDER BY played_at_ms, id`
	rows, err := q.db.QueryContext(ctx, query, userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var at int64
	for rows.Next() {
		if err := rows.Scan(&at); err != nil {
			return err
		}
		yield(at)
	}
	return rows.Err()
}
