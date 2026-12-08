-- name: GetAlbumTracklist :one
SELECT * FROM album_tracklists WHERE album_id = ?;

-- name: PutAlbumTracklist :exec
INSERT INTO album_tracklists (album_id, entries_json, fetched_at_ms, source_id) VALUES (?, ?, ?, ?)
ON CONFLICT (album_id) DO UPDATE SET entries_json = excluded.entries_json,
    fetched_at_ms = excluded.fetched_at_ms, source_id = excluded.source_id
WHERE (excluded.fetched_at_ms, excluded.source_id) > (album_tracklists.fetched_at_ms, album_tracklists.source_id);

-- name: UpdateAlbumTracklistEntries :exec
UPDATE album_tracklists SET entries_json = sqlc.arg(entries_json)
WHERE album_id = sqlc.arg(album_id) AND entries_json = sqlc.arg(previous_entries);

-- name: ResolveAlbumTracklistEntries :many
-- Resolve by track ID before considering an exact ISRC.
SELECT CAST(entry.key AS INTEGER) AS position,
       CAST(COALESCE(canonical.id, (
           SELECT id FROM tracks
           WHERE direct.id IS NULL AND isrc = json_extract(entry.value, '$.ISRC')
             AND merged_into IS NULL
           ORDER BY id LIMIT 1
       ), 0) AS INTEGER) AS track_id
FROM json_each(sqlc.arg(entries_json)) AS entry
LEFT JOIN tracks AS direct ON direct.spotify_id = json_extract(entry.value, '$.TrackID')
LEFT JOIN tracks AS canonical ON canonical.id = COALESCE(direct.merged_into, direct.id)
ORDER BY position;

-- name: ListLocalAlbumTracks :many
SELECT id, spotify_id, name, merged_into, duration_ms,
       CAST(COALESCE(json_extract(metadata_json, '$.disc_number'), json_extract(metadata_json, '$.DiscNumber'), 0) AS INTEGER) AS disc,
       CAST(COALESCE(json_extract(metadata_json, '$.track_number'), json_extract(metadata_json, '$.TrackNumber'), 0) AS INTEGER) AS track_number
FROM tracks
WHERE album_id = ?
ORDER BY disc, track_number, id;

-- name: ListAlbumTracklistISRCCandidates :many
SELECT tracks.name, artists.spotify_id AS artist_id
FROM artists
JOIN track_artists AS credit ON credit.artist_id = artists.id AND credit.position = 0
JOIN tracks ON tracks.id = credit.track_id
WHERE artists.spotify_id IN (SELECT value FROM json_each(sqlc.arg(artist_ids)))
  AND tracks.isrc IS NOT NULL AND tracks.merged_into IS NULL;
