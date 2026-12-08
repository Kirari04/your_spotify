-- name: GetVisibleStatsDateRange :one
WITH first_play AS (
    SELECT listens.played_at_ms FROM listens
    WHERE listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE AND listens.artist_blacklisted = FALSE
      AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
    ORDER BY listens.played_at_ms ASC LIMIT 1
), last_play AS (
    SELECT listens.played_at_ms FROM listens
    WHERE listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE AND listens.artist_blacklisted = FALSE
      AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
    ORDER BY listens.played_at_ms DESC LIMIT 1
)
SELECT first_play.played_at_ms AS first_played_at_ms, last_play.played_at_ms AS last_played_at_ms
FROM first_play, last_play;

-- name: GetVisibleStatsTotals :one
SELECT COUNT(*) AS plays, CAST(COALESCE(SUM(duration_ms), 0) AS INTEGER) AS duration_ms
FROM listens
WHERE user_id = sqlc.arg(user_id) AND removed = FALSE AND artist_blacklisted = FALSE
  AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms);

-- name: ListStatsTopItems :many
WITH counts AS (
    SELECT CASE CAST(sqlc.arg(kind) AS TEXT)
               WHEN 'song' THEN track_id WHEN 'album' THEN album_id ELSE primary_artist_id
           END AS item_id,
           COUNT(*) AS plays, CAST(SUM(duration_ms) AS INTEGER) AS duration_ms,
           COUNT(DISTINCT track_id) AS distinct_songs,
           CASE CAST(sqlc.arg(metric) AS TEXT) WHEN 'duration' THEN SUM(duration_ms) ELSE COUNT(*) END AS sort_score
    FROM listens
    WHERE user_id = sqlc.arg(user_id) AND removed = FALSE AND artist_blacklisted = FALSE
      AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
    GROUP BY item_id
), totals AS (
    SELECT CAST(SUM(plays) AS INTEGER) AS total_plays,
           CAST(SUM(duration_ms) AS INTEGER) AS total_duration_ms
    FROM counts
)
SELECT CAST(counts.item_id AS INTEGER) AS item_id,
       CAST(COALESCE(tracks.spotify_id, albums.spotify_id, artists.spotify_id) AS TEXT) AS spotify_id,
       CAST(counts.plays AS INTEGER) AS plays, CAST(counts.duration_ms AS INTEGER) AS duration_ms,
       CAST(counts.distinct_songs AS INTEGER) AS distinct_songs,
       totals.total_plays, totals.total_duration_ms
FROM counts CROSS JOIN totals
LEFT JOIN tracks ON CAST(sqlc.arg(kind) AS TEXT) = 'song' AND tracks.id = counts.item_id
LEFT JOIN albums ON CAST(sqlc.arg(kind) AS TEXT) = 'album' AND albums.id = counts.item_id
LEFT JOIN artists ON CAST(sqlc.arg(kind) AS TEXT) = 'artist' AND artists.id = counts.item_id
WHERE counts.item_id IS NOT NULL
ORDER BY counts.sort_score DESC,
         spotify_id COLLATE BINARY
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: ListStatsCollaborativeCounts :many
WITH counts AS (
    SELECT CASE CAST(sqlc.arg(kind) AS TEXT)
               WHEN 'song' THEN track_id WHEN 'album' THEN album_id ELSE primary_artist_id
           END AS item_id,
           COUNT(*) AS plays, CAST(SUM(duration_ms) AS INTEGER) AS duration_ms
    FROM listens
    WHERE user_id = sqlc.arg(user_id) AND removed = FALSE AND artist_blacklisted = FALSE
      AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
    GROUP BY item_id
)
SELECT CAST(COALESCE(tracks.spotify_id, albums.spotify_id, artists.spotify_id, '') AS TEXT) AS spotify_id,
       CAST(counts.plays AS INTEGER) AS plays, counts.duration_ms
FROM counts
LEFT JOIN tracks ON CAST(sqlc.arg(kind) AS TEXT) = 'song' AND tracks.id = counts.item_id
LEFT JOIN albums ON CAST(sqlc.arg(kind) AS TEXT) = 'album' AND albums.id = counts.item_id
LEFT JOIN artists ON CAST(sqlc.arg(kind) AS TEXT) = 'artist' AND artists.id = counts.item_id;

-- name: GetStatsAlbumByID :one
SELECT * FROM albums WHERE id = ?;

-- name: GetStatsArtistByID :one
SELECT * FROM artists WHERE id = ?;

-- name: GetStatsDetailCounts :one
SELECT COUNT(*) AS plays, CAST(COALESCE(SUM(duration_ms), 0) AS INTEGER) AS duration_ms,
       COUNT(DISTINCT track_id) AS distinct_songs,
       CAST(COALESCE(SUM(primary_artist_id = CAST(sqlc.arg(item_id) AS INTEGER)), 0) AS INTEGER) AS primary_plays,
       CAST(COALESCE(MIN(played_at_ms), 0) AS INTEGER) AS first_played_at_ms,
       CAST(COALESCE(MAX(played_at_ms), 0) AS INTEGER) AS last_played_at_ms
FROM listens
WHERE user_id = sqlc.arg(user_id) AND removed = FALSE
  AND track_id >= sqlc.arg(first_track_id) AND track_id <= sqlc.arg(last_track_id)
  AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
  AND (CAST(sqlc.arg(kind) AS TEXT) <> 'album' OR album_id = CAST(sqlc.arg(item_id) AS INTEGER))
  AND (CAST(sqlc.arg(kind) AS TEXT) <> 'artist' OR EXISTS (
      SELECT 1 FROM listen_artists
      WHERE listen_artists.listen_id = listens.id AND listen_artists.artist_id = sqlc.arg(item_id)
  ));

-- name: ListStatsDetailListens :many
WITH ordering AS (SELECT CAST(sqlc.arg(oldest_tie) AS BOOLEAN) AS oldest)
SELECT id, played_at_ms, duration_ms, track_id, original_track_id, album_id, primary_artist_id, artist_blacklisted
FROM listens
WHERE user_id = sqlc.arg(user_id) AND removed = FALSE
  AND track_id >= sqlc.arg(first_track_id) AND track_id <= sqlc.arg(last_track_id)
  AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
  AND (CAST(sqlc.arg(kind) AS TEXT) <> 'album' OR album_id = CAST(sqlc.arg(item_id) AS INTEGER))
  AND (CAST(sqlc.arg(kind) AS TEXT) <> 'artist' OR EXISTS (
      SELECT 1 FROM listen_artists
      WHERE listen_artists.listen_id = listens.id AND listen_artists.artist_id = sqlc.arg(item_id)
  ))
ORDER BY CASE (SELECT oldest FROM ordering) WHEN TRUE THEN id ELSE -id END ASC
LIMIT 1;

-- name: ListStatsRecentSongListens :many
SELECT id, played_at_ms, duration_ms, track_id, original_track_id, album_id, primary_artist_id, artist_blacklisted
FROM listens
WHERE user_id = sqlc.arg(user_id) AND track_id = sqlc.arg(track_id) AND removed = FALSE
  AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
ORDER BY played_at_ms DESC, id DESC
LIMIT 11;

-- name: ListStatsSessionListens :many
SELECT id, played_at_ms, duration_ms, track_id, original_track_id, album_id, primary_artist_id, artist_blacklisted
FROM listens
WHERE user_id = sqlc.arg(user_id) AND removed = FALSE AND artist_blacklisted = FALSE
  AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
ORDER BY played_at_ms, id;

-- name: ListStatsDetailGroups :many
WITH counts AS (
    SELECT CASE CAST(sqlc.arg(group_kind) AS TEXT) WHEN 'song' THEN track_id ELSE album_id END AS group_id,
           COUNT(*) AS plays, CAST(SUM(duration_ms) AS INTEGER) AS duration_ms,
           COUNT(DISTINCT track_id) AS distinct_songs
    FROM listens
    WHERE user_id = sqlc.arg(user_id) AND removed = FALSE
      AND track_id >= sqlc.arg(first_track_id) AND track_id <= sqlc.arg(last_track_id)
      AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
      AND (CAST(sqlc.arg(kind) AS TEXT) <> 'album' OR album_id = CAST(sqlc.arg(item_id) AS INTEGER))
      AND (CAST(sqlc.arg(kind) AS TEXT) <> 'artist' OR EXISTS (
          SELECT 1 FROM listen_artists
          WHERE listen_artists.listen_id = listens.id AND listen_artists.artist_id = sqlc.arg(item_id)
      ))
    GROUP BY group_id
)
SELECT CAST(counts.group_id AS INTEGER) AS item_id,
       CAST(COALESCE(tracks.spotify_id, albums.spotify_id) AS TEXT) AS spotify_id,
       CAST(counts.plays AS INTEGER) AS plays,
       CAST(counts.duration_ms AS INTEGER) AS duration_ms,
       CAST(counts.distinct_songs AS INTEGER) AS distinct_songs
FROM counts
LEFT JOIN tracks ON CAST(sqlc.arg(group_kind) AS TEXT) = 'song' AND tracks.id = counts.group_id
LEFT JOIN albums ON CAST(sqlc.arg(group_kind) AS TEXT) = 'album' AND albums.id = counts.group_id
WHERE counts.group_id IS NOT NULL
ORDER BY counts.plays DESC, spotify_id COLLATE BINARY
LIMIT sqlc.arg(page_size);

-- name: ListStatsDetailRank :many
WITH counts AS (
    SELECT CASE CAST(sqlc.arg(kind) AS TEXT)
               WHEN 'song' THEN track_id WHEN 'album' THEN album_id ELSE primary_artist_id
           END AS item_id, COUNT(*) AS plays
    FROM listens
    WHERE user_id = sqlc.arg(user_id) AND removed = FALSE
      AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
    GROUP BY item_id
), ranked AS (
    SELECT counts.item_id, counts.plays,
           CAST(COALESCE(tracks.spotify_id, albums.spotify_id, artists.spotify_id, '') AS TEXT) AS spotify_id,
           ROW_NUMBER() OVER (ORDER BY counts.plays DESC,
               COALESCE(tracks.spotify_id, albums.spotify_id, artists.spotify_id, '') COLLATE BINARY) AS position,
           COUNT(*) OVER () AS population
    FROM counts
    LEFT JOIN tracks ON CAST(sqlc.arg(kind) AS TEXT) = 'song' AND tracks.id = counts.item_id
    LEFT JOIN albums ON CAST(sqlc.arg(kind) AS TEXT) = 'album' AND albums.id = counts.item_id
    LEFT JOIN artists ON CAST(sqlc.arg(kind) AS TEXT) = 'artist' AND artists.id = counts.item_id
), target AS (
    SELECT ranked.position FROM ranked WHERE ranked.item_id = CAST(sqlc.arg(item_id) AS INTEGER)
)
SELECT ranked.spotify_id, CAST(ranked.plays AS INTEGER) AS plays,
       CAST(ranked.position AS INTEGER) AS position, CAST(ranked.population AS INTEGER) AS population,
       CAST(target.position AS INTEGER) AS target_position
FROM ranked, target
WHERE ranked.position BETWEEN MAX(1, target.position - 1) AND MAX(1, target.position - 1) + 2
ORDER BY ranked.position;

-- name: ListStatsAlbumElsewhere :many
WITH album_songs AS (
    SELECT COALESCE(merged_into, id) AS track_id FROM tracks WHERE tracks.album_id = sqlc.arg(target_album_id)
    UNION
    SELECT listens.track_id FROM listens WHERE listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
      AND listens.album_id = sqlc.arg(target_album_id)
      AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
), counts AS (
    SELECT listens.track_id, listens.album_id, COUNT(*) AS plays,
           CAST(SUM(listens.duration_ms) AS INTEGER) AS duration_ms
    FROM album_songs
    JOIN listens ON listens.track_id = album_songs.track_id
    WHERE listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
      AND listens.album_id <> sqlc.arg(target_album_id)
      AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
    GROUP BY listens.track_id, listens.album_id
)
SELECT CAST(counts.track_id AS INTEGER) AS track_id,
       CAST(counts.album_id AS INTEGER) AS album_id, tracks.spotify_id AS track_spotify_id,
       CAST(NOT EXISTS (
           SELECT 1 FROM listens
           WHERE listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
             AND listens.track_id = counts.track_id AND listens.album_id = sqlc.arg(target_album_id)
             AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
       ) AS BOOLEAN) AS only_elsewhere,
       CAST(counts.plays AS INTEGER) AS plays, CAST(counts.duration_ms AS INTEGER) AS duration_ms
FROM counts
JOIN tracks ON tracks.id = counts.track_id
JOIN albums ON albums.id = counts.album_id
ORDER BY counts.plays DESC, albums.spotify_id COLLATE BINARY, tracks.spotify_id COLLATE BINARY;
