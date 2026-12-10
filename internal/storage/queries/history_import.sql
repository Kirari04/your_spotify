-- name: GetOwnedHistoryImportJob :one
SELECT import_jobs.* FROM import_jobs JOIN users ON import_jobs.user_id = users.id
WHERE import_jobs.id = sqlc.arg(job_id) AND users.spotify_id = sqlc.arg(owner_spotify_id)
  AND import_jobs.kind IN ('privacy', 'full-privacy');

-- name: ListOwnedHistoryImportJobs :many
SELECT * FROM import_jobs WHERE user_id = sqlc.arg(user_id)
  AND kind IN ('privacy', 'full-privacy')
  AND id < sqlc.arg(before_id)
ORDER BY id DESC LIMIT sqlc.arg(page_size);

-- name: ListHistoryImportPlanningListens :many
SELECT listens.id, listens.played_at_ms, tracks.spotify_id
FROM listens JOIN tracks ON listens.original_track_id = tracks.id
WHERE listens.user_id = sqlc.arg(user_id)
  AND listens.played_at_ms >= sqlc.arg(first_ms) AND listens.played_at_ms <= sqlc.arg(last_ms)
  AND (listens.played_at_ms, listens.id) > (sqlc.arg(after_ms), sqlc.arg(after_id))
ORDER BY listens.played_at_ms, listens.id LIMIT sqlc.arg(page_size);

-- name: ListHistoryImportPollCandidates :many
SELECT listens.id, listens.played_at_ms
FROM listens
WHERE listens.user_id = sqlc.arg(user_id)
  AND (listens.played_at_ms, listens.id) < (sqlc.arg(before_ms), sqlc.arg(before_id))
  AND NOT EXISTS (SELECT 1 FROM history_imported_listens WHERE listen_id = listens.id)
ORDER BY listens.played_at_ms DESC, listens.id DESC LIMIT sqlc.arg(page_size);

-- name: ListHistoryImportTrackFacts :many
SELECT source.spotify_id,
       CAST(COALESCE(
           CASE WHEN target.id IS NULL THEN source.isrc ELSE target.isrc END,
           (SELECT alias.isrc FROM tracks AS alias
            WHERE alias.merged_into = COALESCE(target.id, source.id) AND alias.isrc IS NOT NULL
            ORDER BY alias.id LIMIT 1),
           ''
       ) AS TEXT) AS family_isrc,
       CAST(COALESCE(json_extract(source.metadata_json, '$.spotify_catalog_checked'), 0) AS INTEGER) AS catalog_checked,
       CAST(COALESCE(target.spotify_id, '') AS TEXT) AS merged_spotify_id
FROM tracks AS source LEFT JOIN tracks AS target ON target.id = source.merged_into
WHERE source.spotify_id IN (sqlc.slice('spotify_ids'));

-- name: GetHistoryImportCatalogTrack :one
SELECT tracks.id, tracks.name, tracks.isrc, tracks.duration_ms,
       CAST(COALESCE(json_extract(tracks.metadata_json, '$.spotify_catalog_checked'), 0) AS INTEGER) AS catalog_checked,
       CAST(COALESCE(albums.spotify_id, '') AS TEXT) AS album_spotify_id
FROM tracks LEFT JOIN albums ON albums.id = tracks.album_id WHERE tracks.spotify_id = ?;

-- name: GetHistoryImportISRCMatch :one
SELECT id FROM tracks WHERE isrc = ? AND merged_into IS NULL ORDER BY id LIMIT 1;

-- name: FindHistoryImportRawDuplicate :one
SELECT id FROM listens
WHERE user_id = sqlc.arg(user_id) AND original_track_id = sqlc.arg(track_id)
  AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
LIMIT 1;

-- name: FindHistoryImportISRCDuplicate :one
SELECT id FROM listens
WHERE user_id = sqlc.arg(user_id)
  AND played_at_ms >= sqlc.arg(first_ms) AND played_at_ms <= sqlc.arg(last_ms)
  AND track_id IN (
    SELECT COALESCE(merged_into, id) FROM tracks WHERE isrc = sqlc.arg(isrc)
  )
LIMIT 1;

-- name: MoveHistoryImportListen :execrows
UPDATE listens SET played_at_ms = sqlc.arg(to_ms)
WHERE listens.id = sqlc.arg(listen_id) AND listens.user_id = sqlc.arg(user_id)
  AND listens.played_at_ms = sqlc.arg(from_ms)
  AND NOT EXISTS (
    SELECT 1 FROM listens AS neighbor
    WHERE neighbor.user_id = listens.user_id AND neighbor.original_track_id = listens.original_track_id
      AND neighbor.id <> listens.id
      AND neighbor.played_at_ms >= sqlc.arg(first_ms) AND neighbor.played_at_ms <= sqlc.arg(last_ms)
  );

-- name: MarkHistoryImportedListen :exec
INSERT INTO history_imported_listens (listen_id) VALUES (?);

-- name: PutHistoryImportSourceRange :exec
INSERT INTO history_import_source_ranges (job_id, file_index, first_ms, last_ms)
VALUES (?, ?, ?, ?);

-- name: GetHistoryImportPlanPart :one
SELECT payload FROM history_import_plan_parts WHERE job_id = ? AND part = ?;

-- name: PutHistoryImportPlanPart :exec
INSERT INTO history_import_plan_parts (job_id, part, payload) VALUES (?, ?, ?);

-- name: GetHistoryImportResolution :one
SELECT track_json, prepared FROM history_import_resolutions
WHERE job_id = ? AND track_id = ? AND title = ? AND artist = ?;

-- name: PutHistoryImportResolution :exec
INSERT INTO history_import_resolutions (job_id, track_id, title, artist, track_json, prepared)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(job_id, track_id, title, artist) DO UPDATE SET prepared = TRUE
WHERE excluded.prepared = TRUE AND history_import_resolutions.track_json = excluded.track_json;

-- name: GetHistoryImportStagedCatalog :one
SELECT payload FROM history_import_catalog WHERE job_id = ? AND track_id = ?;

-- name: PutHistoryImportStagedCatalog :exec
INSERT INTO history_import_catalog (job_id, track_id, payload) VALUES (?, ?, ?)
ON CONFLICT(job_id, track_id) DO UPDATE SET payload = excluded.payload;

-- name: ListHistoryImportCachedTrackFacts :many
SELECT track_id,
       CAST(COALESCE(json_extract(track_json, '$.ID'), '') AS TEXT) AS returned_id,
       CAST(COALESCE(json_extract(track_json, '$.ISRC'), '') AS TEXT) AS isrc
FROM history_import_resolutions
WHERE job_id = sqlc.arg(job_id) AND title = '' AND artist = ''
  AND track_id IN (sqlc.slice('track_ids'));

-- name: ListHistoryImportStagedTrackFacts :many
SELECT track_id, CAST(COALESCE(json_extract(payload, '$.ISRC'), '') AS TEXT) AS isrc
FROM history_import_catalog
WHERE job_id = sqlc.arg(job_id) AND track_id IN (sqlc.slice('track_ids'));

-- name: HasLiveHistoryImportUpload :one
SELECT EXISTS (
    SELECT 1 FROM import_jobs WHERE upload_path = sqlc.arg(path)
    AND status NOT IN ('success', 'failure-removed')
);

-- name: DeleteHistoryImportPlanParts :exec
DELETE FROM history_import_plan_parts WHERE job_id = ?;

-- name: DeleteHistoryImportResolutions :exec
DELETE FROM history_import_resolutions WHERE job_id = ?;

-- name: DeleteHistoryImportCatalog :exec
DELETE FROM history_import_catalog WHERE job_id = ?;

-- name: PutUnpublishedHistoryImportPlanPart :exec
INSERT INTO history_import_plan_parts (job_id, part, payload) VALUES (?, ?, ?)
ON CONFLICT(job_id, part) DO UPDATE SET payload = excluded.payload;
