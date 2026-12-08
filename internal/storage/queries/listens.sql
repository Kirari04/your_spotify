-- name: InsertListen :one
INSERT INTO listens (user_id, track_id, original_track_id, album_id, primary_artist_id, played_at_ms, duration_ms, removed, artist_blacklisted)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id;

-- name: AddListenArtist :exec
INSERT INTO listen_artists (listen_id, position, artist_id) VALUES (?, ?, ?);

-- name: FindDuplicateListen :one
SELECT id FROM listens
WHERE user_id = sqlc.arg(user_id) AND track_id = sqlc.arg(track_id)
  AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
ORDER BY played_at_ms, id LIMIT 1;

-- name: SetOwnedListensRemoved :execrows
UPDATE listens SET removed = sqlc.arg(removed)
WHERE user_id = sqlc.arg(user_id) AND removed <> sqlc.arg(removed) AND id IN (sqlc.slice('listen_ids'));

-- name: ListBlacklistedArtistIDs :many
SELECT artist_id FROM user_blacklisted_artists WHERE user_id = ? ORDER BY artist_id;

-- name: AddBlacklistedArtist :exec
INSERT INTO user_blacklisted_artists (user_id, artist_id) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: DeleteBlacklistedArtist :exec
DELETE FROM user_blacklisted_artists WHERE user_id = ? AND artist_id = ?;

-- name: CountBlacklistedArtist :one
SELECT COUNT(*) FROM user_blacklisted_artists WHERE user_id = ? AND artist_id = ?;

-- name: SetListensByPrimaryArtistBlacklisted :exec
UPDATE listens SET artist_blacklisted = ?
WHERE user_id = ? AND primary_artist_id = ?;

-- name: GetListen :one
SELECT * FROM listens WHERE id = ? AND user_id = ?;

-- name: CountUserListensByVisibility :many
SELECT removed, artist_blacklisted, COUNT(*) AS count,
       CAST(MIN(played_at_ms) AS INTEGER) AS first_played_at_ms,
       CAST(MAX(played_at_ms) AS INTEGER) AS last_played_at_ms
FROM listens WHERE user_id = ?
GROUP BY removed, artist_blacklisted;

-- name: ListVisibleHistory :many
SELECT listens.id, listens.played_at_ms, listens.duration_ms, listens.removed,
       tracks.spotify_id AS track_spotify_id, tracks.name AS track_name,
       CAST(COALESCE(albums.spotify_id, '') AS TEXT) AS album_spotify_id,
       CAST(COALESCE(albums.name, '') AS TEXT) AS album_name,
       CAST(COALESCE(albums.cover_url, '') AS TEXT) AS cover_url
FROM listens
JOIN tracks ON tracks.id = listens.track_id
LEFT JOIN albums ON albums.id = listens.album_id
WHERE listens.user_id = sqlc.arg(user_id) AND listens.removed = FALSE AND listens.artist_blacklisted = FALSE AND listens.legacy_hidden = FALSE
  AND listens.played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
  AND (listens.played_at_ms, listens.id) < (sqlc.arg(before_ms), sqlc.arg(before_id))
ORDER BY listens.played_at_ms DESC, listens.id DESC
LIMIT sqlc.arg(page_size);

-- name: ListRemovedHistory :many
SELECT listens.id, listens.played_at_ms, listens.duration_ms, listens.removed,
       tracks.spotify_id AS track_spotify_id, tracks.name AS track_name,
       CAST(COALESCE(albums.spotify_id, '') AS TEXT) AS album_spotify_id,
       CAST(COALESCE(albums.name, '') AS TEXT) AS album_name,
       CAST(COALESCE(albums.cover_url, '') AS TEXT) AS cover_url
FROM listens
JOIN tracks ON tracks.id = listens.track_id
LEFT JOIN albums ON albums.id = listens.album_id
WHERE listens.user_id = sqlc.arg(user_id) AND listens.removed = TRUE
  AND listens.played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
  AND (listens.played_at_ms, listens.id) < (sqlc.arg(before_ms), sqlc.arg(before_id))
ORDER BY listens.played_at_ms DESC, listens.id DESC
LIMIT sqlc.arg(page_size);

-- name: ListListenArtists :many
SELECT listen_artists.listen_id, artists.spotify_id, artists.name
FROM listen_artists JOIN artists ON artists.id = listen_artists.artist_id
WHERE listen_artists.listen_id IN (sqlc.slice('listen_ids'))
ORDER BY listen_artists.listen_id, listen_artists.position;
