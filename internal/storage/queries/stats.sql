-- name: GetVisibleStatsDateRange :one
WITH first_play AS (
    SELECT listens.played_at_ms FROM listens INDEXED BY listens_visible_history
    WHERE listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE AND listens.artist_blacklisted = FALSE AND listens.legacy_hidden = FALSE
      AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
    ORDER BY listens.played_at_ms ASC LIMIT 1
), last_play AS (
    SELECT listens.played_at_ms FROM listens INDEXED BY listens_visible_history
    WHERE listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE AND listens.artist_blacklisted = FALSE AND listens.legacy_hidden = FALSE
      AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
    ORDER BY listens.played_at_ms DESC LIMIT 1
)
SELECT first_play.played_at_ms AS first_played_at_ms, last_play.played_at_ms AS last_played_at_ms
FROM first_play, last_play;

-- name: GetVisibleStatsTotals :one
SELECT COUNT(*) AS plays, CAST(COALESCE(SUM(duration_ms), 0) AS INTEGER) AS duration_ms
FROM listens
WHERE user_id = sqlc.arg(user_id) AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE
  AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms);

-- name: ListStatsTopItems :many
-- Artists get one play and the full duration from each listen that credits
-- them or records them as its primary artist, so a listen with several artists
-- counts once for each of them. Totals count each listen once, including
-- listens without a stored artist.
WITH counts AS (
    SELECT CASE CAST(sqlc.arg(kind) AS TEXT) WHEN 'song' THEN listens.track_id ELSE listens.album_id END AS item_id,
           COUNT(*) AS plays, CAST(SUM(listens.duration_ms) AS INTEGER) AS duration_ms,
           COUNT(DISTINCT listens.track_id) AS distinct_songs,
           CASE CAST(sqlc.arg(metric) AS TEXT) WHEN 'duration' THEN SUM(listens.duration_ms) ELSE COUNT(*) END AS sort_score
    FROM listens
    WHERE CAST(sqlc.arg(kind) AS TEXT) <> 'artist'
      AND listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
      AND listens.artist_blacklisted = FALSE AND listens.legacy_hidden = FALSE
      AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
    GROUP BY item_id
    UNION ALL
    SELECT credited.artist_id AS item_id,
           COUNT(*) AS plays, CAST(SUM(credited.duration_ms) AS INTEGER) AS duration_ms,
           COUNT(DISTINCT credited.track_id) AS distinct_songs,
           CASE CAST(sqlc.arg(metric) AS TEXT) WHEN 'duration' THEN SUM(credited.duration_ms) ELSE COUNT(*) END AS sort_score
    FROM (
        -- The covering visible history index holds every column these scans read.
        SELECT credit.artist_id, listens.track_id, listens.duration_ms
        FROM listens INDEXED BY listens_visible_history
        CROSS JOIN listen_artists AS credit ON credit.listen_id = listens.id
        WHERE CAST(sqlc.arg(kind) AS TEXT) = 'artist'
          AND listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
          AND listens.artist_blacklisted = FALSE AND listens.legacy_hidden = FALSE
          AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
          -- A recording can credit the same artist more than once. Keep the first
          -- credit, and seek the earlier credits of the listen by primary key.
          AND (credit.position = 0 OR NOT EXISTS (
              SELECT 1 FROM listen_artists AS earlier
              WHERE earlier.listen_id = credit.listen_id AND earlier.position < credit.position
                AND +earlier.artist_id = credit.artist_id
          ))
        UNION ALL
        -- Migrated credits that did not resolve can leave out the recorded
        -- primary artist, who still gets the listen.
        SELECT listens.primary_artist_id, listens.track_id, listens.duration_ms
        FROM listens INDEXED BY listens_visible_history
        WHERE CAST(sqlc.arg(kind) AS TEXT) = 'artist'
          AND listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
          AND listens.artist_blacklisted = FALSE AND listens.legacy_hidden = FALSE
          AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
          AND listens.primary_artist_id IS NOT NULL
          AND NOT EXISTS (
              SELECT 1 FROM listen_artists AS credit
              WHERE credit.listen_id = listens.id AND +credit.artist_id = listens.primary_artist_id
          )
    ) AS credited
    GROUP BY credited.artist_id
), listened AS (
    -- Song and album groups, with the unknown album, split the listens.
    -- Artist groups overlap and skip listens without an artist, so count the listens.
    SELECT SUM(counts.plays) AS plays, SUM(counts.duration_ms) AS duration_ms
    FROM counts WHERE CAST(sqlc.arg(kind) AS TEXT) <> 'artist'
    UNION ALL
    SELECT COUNT(*), SUM(listens.duration_ms)
    FROM listens
    WHERE CAST(sqlc.arg(kind) AS TEXT) = 'artist'
      AND listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
      AND listens.artist_blacklisted = FALSE AND listens.legacy_hidden = FALSE
      AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
), totals AS (
    SELECT CAST(COALESCE(SUM(plays), 0) AS INTEGER) AS total_plays,
           CAST(COALESCE(SUM(duration_ms), 0) AS INTEGER) AS total_duration_ms
    FROM listened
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
    WHERE user_id = sqlc.arg(user_id) AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE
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

-- name: ListStatsSessionListens :many
SELECT id, played_at_ms, duration_ms, track_id, original_track_id, album_id, primary_artist_id, artist_blacklisted
FROM listens INDEXED BY listens_visible_history
WHERE user_id = sqlc.arg(user_id) AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE
  AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
ORDER BY played_at_ms, id;

-- name: ListStatsDetailRank :many
-- Artists rank by every listen that credits them or records them as its
-- primary artist, as their detail page counts.
WITH counts AS (
    SELECT CASE CAST(sqlc.arg(kind) AS TEXT) WHEN 'song' THEN listens.track_id ELSE listens.album_id END AS item_id,
           COUNT(*) AS plays
    FROM listens
    WHERE CAST(sqlc.arg(kind) AS TEXT) <> 'artist'
      AND listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
      AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
    GROUP BY item_id
    UNION ALL
    SELECT credited.artist_id AS item_id, COUNT(*) AS plays
    FROM (
        SELECT credit.artist_id
        FROM listens
        CROSS JOIN listen_artists AS credit ON credit.listen_id = listens.id
        WHERE CAST(sqlc.arg(kind) AS TEXT) = 'artist'
          AND listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
          AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
          AND (credit.position = 0 OR NOT EXISTS (
              SELECT 1 FROM listen_artists AS earlier
              WHERE earlier.listen_id = credit.listen_id AND earlier.position < credit.position
                AND +earlier.artist_id = credit.artist_id
          ))
        UNION ALL
        SELECT listens.primary_artist_id
        FROM listens
        WHERE CAST(sqlc.arg(kind) AS TEXT) = 'artist'
          AND listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
          AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
          AND listens.primary_artist_id IS NOT NULL
          AND NOT EXISTS (
              SELECT 1 FROM listen_artists AS credit
              WHERE credit.listen_id = listens.id AND +credit.artist_id = listens.primary_artist_id
          )
    ) AS credited
    GROUP BY credited.artist_id
), ranked AS (
    SELECT counts.item_id, counts.plays,
           CAST(COALESCE(tracks.spotify_id, albums.spotify_id, artists.spotify_id, '') AS TEXT) AS spotify_id,
           CAST(COALESCE(tracks.name, albums.name, artists.name, '') AS TEXT) AS name,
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
       CAST(target.position AS INTEGER) AS target_position, ranked.name
FROM ranked, target
WHERE ranked.position BETWEEN MAX(1, target.position - 1) AND MAX(1, target.position - 1) + 2
ORDER BY ranked.position;

-- name: ListStatsAlbumElsewhere :many
WITH album_songs AS (
    SELECT COALESCE(merged_into, id) AS track_id FROM tracks WHERE tracks.album_id = sqlc.arg(target_album_id)
    UNION
    SELECT CAST(value AS INTEGER) FROM json_each(sqlc.arg(tracklist_recordings))
    UNION
    -- Keep the recorded branch scoped to the album before sorting the UNION.
    SELECT listens.track_id FROM listens INDEXED BY listens_album_detail_history
    WHERE listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE
      AND listens.album_id = sqlc.arg(target_album_id)
      AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
), counts AS (
    SELECT listens.track_id, listens.album_id, COUNT(*) AS plays,
           CAST(SUM(listens.duration_ms) AS INTEGER) AS duration_ms
    FROM album_songs
    CROSS JOIN listens ON listens.track_id = album_songs.track_id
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
