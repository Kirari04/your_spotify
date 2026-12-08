-- name: UpsertArtist :one
INSERT INTO artists (spotify_id, name, metadata_json) VALUES (?, ?, ?)
ON CONFLICT (spotify_id) DO UPDATE SET name = excluded.name, metadata_json = excluded.metadata_json
RETURNING *;

-- name: UpsertAlbum :one
INSERT INTO albums (spotify_id, name, cover_url, metadata_json) VALUES (?, ?, ?, ?)
ON CONFLICT (spotify_id) DO UPDATE SET
    name = excluded.name, cover_url = excluded.cover_url, metadata_json = excluded.metadata_json
RETURNING *;

-- name: UpsertTrack :one
INSERT INTO tracks (spotify_id, name, album_id, duration_ms, isrc, metadata_json) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (spotify_id) DO UPDATE SET
    name = excluded.name, album_id = excluded.album_id, duration_ms = excluded.duration_ms,
    isrc = COALESCE(excluded.isrc, tracks.isrc), metadata_json = excluded.metadata_json
RETURNING *;

-- name: GetArtistBySpotifyID :one
SELECT * FROM artists WHERE spotify_id = ?;

-- name: GetAlbumBySpotifyID :one
SELECT * FROM albums WHERE spotify_id = ?;

-- name: GetTrackBySpotifyID :one
SELECT * FROM tracks WHERE spotify_id = ?;

-- name: GetTrack :one
SELECT * FROM tracks WHERE id = ?;

-- name: ListTracksByISRC :many
SELECT * FROM tracks WHERE isrc = ? ORDER BY id;

-- name: ClearTrackArtists :exec
DELETE FROM track_artists WHERE track_id = ?;

-- name: AddTrackArtist :exec
INSERT INTO track_artists (track_id, position, artist_id) VALUES (?, ?, ?);

-- name: PutTrackArtist :exec
INSERT INTO track_artists (track_id, position, artist_id) VALUES (?, ?, ?)
ON CONFLICT (track_id, position) DO UPDATE SET artist_id = excluded.artist_id
WHERE track_artists.artist_id <> excluded.artist_id;

-- name: TrimTrackArtists :exec
DELETE FROM track_artists WHERE track_id = ? AND position >= sqlc.arg(positions);

-- name: ListTrackArtists :many
SELECT artists.* FROM track_artists
JOIN artists ON artists.id = track_artists.artist_id
WHERE track_artists.track_id = ? ORDER BY track_artists.position;

-- name: ClearAlbumArtists :exec
DELETE FROM album_artists WHERE album_id = ?;

-- name: AddAlbumArtist :exec
INSERT INTO album_artists (album_id, position, artist_id) VALUES (?, ?, ?);

-- name: PutAlbumArtist :exec
INSERT INTO album_artists (album_id, position, artist_id) VALUES (?, ?, ?)
ON CONFLICT (album_id, position) DO UPDATE SET artist_id = excluded.artist_id
WHERE album_artists.artist_id <> excluded.artist_id;

-- name: TrimAlbumArtists :exec
DELETE FROM album_artists WHERE album_id = ? AND position >= sqlc.arg(positions);

-- name: ListAlbumArtists :many
SELECT artists.* FROM album_artists
JOIN artists ON artists.id = album_artists.artist_id
WHERE album_artists.album_id = ? ORDER BY album_artists.position;

-- name: LinkTrackFamily :exec
UPDATE tracks SET merged_into = sqlc.arg(canonical_id)
WHERE id = sqlc.arg(previous_id) OR merged_into = sqlc.arg(previous_id);

-- name: MoveCanonicalListens :exec
-- Include the owners to use the leading columns of the duplicate lookup index.
UPDATE listens SET track_id = sqlc.arg(canonical_id)
WHERE track_id = sqlc.arg(previous_id) AND user_id IN (SELECT id FROM users);
