package storedb

import (
	"context"
)

type StoryListenRow struct {
	PlayedAtMS int64
	TrackID    string
	ArtistID   string
}

// StreamStoryListens reads visible, canonical track IDs and recorded primary
// artists. An uncredited listen still contributes to overall denominators.
func (q *Queries) StreamStoryListens(ctx context.Context, userID, firstMS, lastMS int64, yield func(StoryListenRow)) error {
	const query = `
SELECT l.played_at_ms, t.spotify_id, COALESCE(a.spotify_id, '')
FROM listens AS l INDEXED BY listens_visible_history
CROSS JOIN tracks AS t ON t.id = l.track_id
LEFT JOIN artists AS a ON a.id = l.primary_artist_id
WHERE l.user_id = ? AND l.removed = FALSE AND l.artist_blacklisted = FALSE AND l.legacy_hidden = FALSE
  AND l.played_at_ms BETWEEN ? AND ?
ORDER BY l.played_at_ms, l.id`
	rows, err := q.db.QueryContext(ctx, query, userID, firstMS, lastMS)
	if err != nil {
		return err
	}
	defer rows.Close()
	var row StoryListenRow
	for rows.Next() {
		if err := rows.Scan(&row.PlayedAtMS, &row.TrackID, &row.ArtistID); err != nil {
			return err
		}
		yield(row)
	}
	return rows.Err()
}

// StreamStoryArtistCredits reads one row per recorded credit on a visible listen.
func (q *Queries) StreamStoryArtistCredits(ctx context.Context, userID int64, yield func(int64, int64)) error {
	const query = `
SELECT l.played_at_ms, c.artist_id
FROM listens AS l INDEXED BY listens_visible_history
CROSS JOIN listen_artists AS c ON c.listen_id = l.id
WHERE l.user_id = ? AND l.removed = FALSE AND l.artist_blacklisted = FALSE AND l.legacy_hidden = FALSE
ORDER BY l.played_at_ms, l.id, c.position`
	rows, err := q.db.QueryContext(ctx, query, userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var at, artist int64
	for rows.Next() {
		if err := rows.Scan(&at, &artist); err != nil {
			return err
		}
		yield(at, artist)
	}
	return rows.Err()
}

// StreamStoryArtistMetadata reads the genre source once per visible primary artist.
func (q *Queries) StreamStoryArtistMetadata(ctx context.Context, userID int64, yield func(string, string) error) error {
	const query = `
SELECT a.spotify_id,
       CASE WHEN json_array_length(mb.genres_json) > 0
            THEN json_set(a.metadata_json, '$.mbGenres', json(mb.genres_json))
            ELSE a.metadata_json END
FROM artists AS a
LEFT JOIN musicbrainz_artist_genres AS mb ON mb.artist_id = a.id
JOIN (
    SELECT DISTINCT primary_artist_id FROM listens
    WHERE user_id = ? AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE
      AND primary_artist_id IS NOT NULL
) AS seen ON seen.primary_artist_id = a.id`
	rows, err := q.db.QueryContext(ctx, query, userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, metadata string
		if err := rows.Scan(&id, &metadata); err != nil {
			return err
		}
		if err := yield(id, metadata); err != nil {
			return err
		}
	}
	return rows.Err()
}

// StreamStoryItemDates reads detail plays. Artist details match recorded
// credits and both kinds include artist-blacklisted listens.
func (q *Queries) StreamStoryItemDates(ctx context.Context, userID, itemID int64, artist bool, yield func(int64)) error {
	const songQuery = `
SELECT played_at_ms FROM listens
WHERE user_id = ? AND track_id = ? AND removed = FALSE
ORDER BY played_at_ms, id`
	const artistQuery = `
SELECT l.played_at_ms FROM listens AS l
JOIN listen_artists AS c ON c.listen_id = l.id
WHERE l.user_id = ? AND c.artist_id = ? AND l.removed = FALSE
ORDER BY l.played_at_ms, l.id, c.position`
	query := songQuery
	if artist {
		query = artistQuery
	}
	rows, err := q.db.QueryContext(ctx, query, userID, itemID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var at int64
		if err := rows.Scan(&at); err != nil {
			return err
		}
		yield(at)
	}
	return rows.Err()
}
