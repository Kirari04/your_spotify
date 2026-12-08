-- name: MongoDestinationHasData :one
SELECT EXISTS (
    SELECT 1 FROM users UNION ALL
    SELECT 1 FROM artists UNION ALL
    SELECT 1 FROM albums UNION ALL
    SELECT 1 FROM tracks UNION ALL
    SELECT 1 FROM listens UNION ALL
    SELECT 1 FROM import_jobs UNION ALL
    SELECT 1 FROM spotify_block UNION ALL
    SELECT 1 FROM spotify_usage UNION ALL
    SELECT 1 FROM spotify_recent_requests UNION ALL
    SELECT 1 FROM spotify_limit_events UNION ALL
    SELECT 1 FROM mongo_source_records UNION ALL
    SELECT 1 FROM migration_checkpoints UNION ALL
    SELECT 1 FROM instance_settings WHERE NOT allow_registrations OR NOT allow_affinity OR spotify_daily_budget <> 4500
);

-- name: PutMongoSourceRecord :exec
INSERT INTO mongo_source_records (collection, source_id, destination_id, details_json, issues_json)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (collection, source_id) DO UPDATE SET
    destination_id = excluded.destination_id, details_json = excluded.details_json, issues_json = excluded.issues_json;

-- name: GetMongoSourceRecord :one
SELECT * FROM mongo_source_records WHERE collection = ? AND source_id = ?;

-- name: GetMongoSourceByDestination :one
SELECT * FROM mongo_source_records WHERE collection = ? AND destination_id = ?;

-- name: PageMongoSourceRecords :many
SELECT * FROM mongo_source_records
WHERE collection = ? AND source_id > sqlc.arg(after_id)
ORDER BY source_id LIMIT sqlc.arg(page_size);

-- name: FindUnmappedMongoTargets :one
SELECT CAST(COALESCE((
    SELECT 'users' FROM users u WHERE NOT EXISTS (
        SELECT 1 FROM mongo_source_records WHERE collection = 'users' AND destination_id = u.id)
    UNION ALL
    SELECT 'artists' FROM artists a WHERE NOT EXISTS (
        SELECT 1 FROM mongo_source_records WHERE collection = 'artists' AND destination_id = a.id)
    UNION ALL
    SELECT 'albums' FROM albums a WHERE NOT EXISTS (
        SELECT 1 FROM mongo_source_records WHERE collection = 'albums' AND destination_id = a.id)
    UNION ALL
    SELECT 'tracks' FROM tracks t WHERE NOT EXISTS (
        SELECT 1 FROM mongo_source_records WHERE collection = 'tracks' AND destination_id = t.id)
    UNION ALL
    SELECT 'listens' FROM listens l WHERE NOT EXISTS (
        SELECT 1 FROM mongo_source_records WHERE collection = 'infos' AND destination_id = l.id)
    UNION ALL
    SELECT 'import_jobs' FROM import_jobs j WHERE NOT EXISTS (
        SELECT 1 FROM mongo_source_records WHERE collection = 'importerstates' AND destination_id = j.id)
    UNION ALL
    SELECT 'spotify_usage' FROM spotify_usage u WHERE NOT EXISTS (
        SELECT 1 FROM mongo_source_records WHERE collection = 'spotifyusages' AND destination_id = u.hour_ms)
    UNION ALL
    SELECT 'spotify_limit_events' FROM spotify_limit_events e WHERE NOT EXISTS (
        SELECT 1 FROM mongo_source_records WHERE collection = 'spotifylimitevents' AND destination_id = e.id)
    UNION ALL
    SELECT 'spotify_block' FROM spotify_block b WHERE NOT EXISTS (
        SELECT 1 FROM mongo_source_records WHERE collection = 'globalpreferences' AND destination_id = b.id)
    UNION ALL
    SELECT 'isrc_enrichment_lookups' FROM isrc_enrichment_lookups l WHERE NOT EXISTS (
        SELECT 1 FROM mongo_source_records WHERE collection = 'isrclookups' AND destination_id = l.track_id)
    UNION ALL
    SELECT 'sessions' FROM sessions
    LIMIT 1
), '') AS TEXT) AS unmapped;

-- name: PutMongoISRCEnrichmentLookup :exec
INSERT INTO isrc_enrichment_lookups (track_id, isrc, fetched_at_ms)
VALUES (?, ?, ?)
ON CONFLICT (track_id) DO UPDATE SET
    isrc = excluded.isrc, fetched_at_ms = excluded.fetched_at_ms, attempts = 0, retry_at_ms = NULL;

-- name: GetMongoISRCEnrichmentLookup :one
SELECT * FROM isrc_enrichment_lookups WHERE track_id = ?;

-- name: PutMongoISRCEnrichmentJob :exec
UPDATE isrc_enrichment_job
SET owner_id = sqlc.narg(owner_id), lookup_state = sqlc.arg(lookup_state),
    retry_at_ms = sqlc.narg(retry_at_ms), slowdown_ms = sqlc.arg(slowdown_ms), lookup_revision = 0,
    applying = FALSE, apply_after_isrc = '', apply_completed_at_ms = sqlc.narg(apply_completed_at_ms),
    tracks_merged = sqlc.arg(tracks_merged), listens_repointed = sqlc.arg(listens_repointed), isrcs_stored = 0
WHERE id = 1;

-- name: GetMongoMusicBrainzGenres :one
SELECT * FROM musicbrainz_artist_genres WHERE artist_id = ?;

-- name: UpsertMongoUser :one
INSERT INTO users (spotify_id, display_name, admin, spotify_reauth_required, share_token, first_listened_at_ms, last_import, id)
VALUES (?, ?, ?, ?, ?, ?, ?, sqlc.narg(id))
ON CONFLICT (id) DO UPDATE SET
    spotify_id = excluded.spotify_id, display_name = excluded.display_name, admin = excluded.admin,
    spotify_reauth_required = excluded.spotify_reauth_required, share_token = excluded.share_token,
    first_listened_at_ms = excluded.first_listened_at_ms, last_import = excluded.last_import
RETURNING id;

-- name: ClearMongoUserBlacklist :exec
DELETE FROM user_blacklisted_artists WHERE user_id = ?;

-- name: SetMongoTrackMerge :exec
UPDATE tracks SET merged_into = ? WHERE id = ?;

-- name: UpsertMongoListen :one
INSERT INTO listens (
    user_id, track_id, original_track_id, album_id, primary_artist_id, played_at_ms, duration_ms,
    removed, artist_blacklisted, legacy_hidden, id
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, sqlc.narg(id))
ON CONFLICT (id) DO UPDATE SET
    user_id = excluded.user_id, track_id = excluded.track_id, original_track_id = excluded.original_track_id,
    album_id = excluded.album_id, primary_artist_id = excluded.primary_artist_id,
    played_at_ms = excluded.played_at_ms, duration_ms = excluded.duration_ms, removed = excluded.removed,
    artist_blacklisted = excluded.artist_blacklisted, legacy_hidden = excluded.legacy_hidden
RETURNING id;

-- name: ClearMongoListenArtists :exec
DELETE FROM listen_artists WHERE listen_id = ?;

-- name: GetMongoListen :one
SELECT listens.*, original.spotify_id AS original_spotify_id, original.merged_into AS canonical_track_id,
       CAST(COALESCE(albums.spotify_id, '') AS TEXT) AS album_spotify_id,
       CAST(COALESCE(primary_artist.spotify_id, '') AS TEXT) AS primary_spotify_id,
       owner.source_id AS owner_source_id
FROM listens
JOIN tracks original ON original.id = listens.original_track_id
JOIN mongo_source_records owner ON owner.collection = 'users' AND owner.destination_id = listens.user_id
LEFT JOIN albums ON albums.id = listens.album_id
LEFT JOIN artists primary_artist ON primary_artist.id = listens.primary_artist_id
WHERE listens.id = ?;

-- name: GetMongoListenArtists :many
SELECT listen_artists.position, artists.spotify_id
FROM listen_artists JOIN artists ON artists.id = listen_artists.artist_id
WHERE listen_artists.listen_id = ? ORDER BY listen_artists.position;

-- name: UpsertMongoImport :one
INSERT INTO import_jobs (
    user_id, kind, status, upload_path, total, position, checkpoint, metadata_json, retry_at_ms, created_at_ms, updated_at_ms, id
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, sqlc.narg(id))
ON CONFLICT (id) DO UPDATE SET
    user_id = excluded.user_id, kind = excluded.kind, status = excluded.status, upload_path = excluded.upload_path,
    total = excluded.total, position = excluded.position, checkpoint = excluded.checkpoint,
    metadata_json = excluded.metadata_json, retry_at_ms = excluded.retry_at_ms,
    created_at_ms = excluded.created_at_ms, updated_at_ms = excluded.updated_at_ms
RETURNING id;

-- name: PutMongoUsage :exec
INSERT INTO spotify_usage (hour_ms, dimension, label, count) VALUES (?, ?, ?, ?)
ON CONFLICT (hour_ms, dimension, label) DO UPDATE SET count = excluded.count;

-- name: PutMongoRecentRequests :exec
INSERT INTO spotify_recent_requests (bucket_ms, count) VALUES (?, ?)
ON CONFLICT (bucket_ms) DO UPDATE SET count = excluded.count;

-- name: ClearMongoRecentRequests :exec
DELETE FROM spotify_recent_requests
WHERE bucket_ms >= sqlc.arg(start_ms) AND bucket_ms < sqlc.arg(end_ms);

-- name: SumMongoRecentRequests :one
SELECT CAST(COALESCE(SUM(count), 0) AS INTEGER) AS count FROM spotify_recent_requests
WHERE bucket_ms >= sqlc.arg(start_ms) AND bucket_ms < sqlc.arg(end_ms);

-- name: ClearMongoUsageHour :exec
DELETE FROM spotify_usage WHERE hour_ms = ?;

-- name: ListMongoUsageHour :many
SELECT * FROM spotify_usage WHERE hour_ms = ?;

-- name: ClearMongoSpotifyBlock :exec
DELETE FROM spotify_block WHERE id = 1;

-- name: UpsertMongoLimitEvent :one
INSERT INTO spotify_limit_events (
    started_at_ms, last_at_ms, kind, source, endpoint, count, gave_up, until_ms, retry_after, body, metadata_json, id
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, sqlc.narg(id))
ON CONFLICT (id) DO UPDATE SET
    started_at_ms = excluded.started_at_ms, last_at_ms = excluded.last_at_ms, kind = excluded.kind,
    source = excluded.source, endpoint = excluded.endpoint, count = excluded.count, gave_up = excluded.gave_up,
    until_ms = excluded.until_ms, retry_after = excluded.retry_after, body = excluded.body, metadata_json = excluded.metadata_json
RETURNING id;

-- name: GetMongoLimitEvent :one
SELECT * FROM spotify_limit_events WHERE id = ?;

-- name: GetMongoArtist :one
SELECT * FROM artists WHERE id = ?;

-- name: GetMongoAlbum :one
SELECT * FROM albums WHERE id = ?;
