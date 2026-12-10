-- name: GetSpotifyTracking :one
SELECT * FROM spotify_tracking WHERE user_id = ?;

-- name: EnsureSpotifyTracking :exec
INSERT INTO spotify_tracking (user_id, recorded_since_ms) VALUES (?, ?)
ON CONFLICT (user_id) DO NOTHING;

-- name: SetSpotifyTrackingCheck :exec
UPDATE spotify_tracking SET last_checked_at_ms = ? WHERE user_id = ?;

-- name: RecordSpotifyTrackingRejection :exec
UPDATE spotify_tracking SET last_rejected_at_ms = ? WHERE user_id = ?;

-- The open interruption, or else the one that ended last.
-- name: LatestSpotifyTrackingInterruption :one
SELECT * FROM spotify_tracking_interruptions
WHERE user_id = ?
ORDER BY ended_at_ms IS NULL DESC, ended_at_ms DESC, id DESC
LIMIT 1;

-- name: InsertSpotifyTrackingInterruption :exec
INSERT INTO spotify_tracking_interruptions (user_id, cause, started_at_ms, ended_at_ms)
VALUES (?, ?, ?, ?);

-- name: CountSpotifyTrackingInterruption :exec
UPDATE spotify_tracking SET interruption_count = interruption_count + 1 WHERE user_id = ?;

-- name: EndSpotifyTrackingInterruption :exec
UPDATE spotify_tracking_interruptions SET ended_at_ms = ? WHERE id = ? AND ended_at_ms IS NULL;

-- The newest interruption beyond the retained ones. History is complete after it ends.
-- name: PrunedSpotifyTrackingBoundary :one
SELECT COALESCE(ended_at_ms, started_at_ms) AS boundary_ms
FROM spotify_tracking_interruptions
WHERE user_id = sqlc.arg(user_id)
ORDER BY started_at_ms DESC, id DESC
LIMIT 1 OFFSET sqlc.arg(keep);

-- name: PruneSpotifyTrackingInterruptions :exec
DELETE FROM spotify_tracking_interruptions
WHERE spotify_tracking_interruptions.user_id = sqlc.arg(user_id)
  AND spotify_tracking_interruptions.id NOT IN (
    SELECT recent.id FROM spotify_tracking_interruptions AS recent
    WHERE recent.user_id = sqlc.arg(user_id)
    ORDER BY recent.started_at_ms DESC, recent.id DESC
    LIMIT sqlc.arg(keep)
  );

-- name: AdvanceSpotifyTrackingHistory :exec
UPDATE spotify_tracking SET recorded_since_ms = MAX(recorded_since_ms, CAST(sqlc.arg(recorded_since_ms) AS INTEGER))
WHERE user_id = sqlc.arg(user_id);

-- name: ListSpotifyTrackingInterruptions :many
SELECT * FROM spotify_tracking_interruptions
WHERE user_id = ?
ORDER BY started_at_ms DESC, id DESC;

-- name: ListAdminSpotifyTrackingInterruptions :many
SELECT spotify_tracking_interruptions.* FROM spotify_tracking_interruptions
WHERE EXISTS (SELECT 1 FROM users AS actor WHERE actor.id = sqlc.arg(actor_id) AND actor.admin)
ORDER BY user_id, started_at_ms DESC, id DESC;

-- name: ListSpotifyTrackingImportRanges :many
SELECT history_import_source_ranges.* FROM import_jobs
JOIN history_import_source_ranges ON history_import_source_ranges.job_id = import_jobs.id
WHERE import_jobs.user_id = ? AND import_jobs.status = 'success'
  AND import_jobs.kind IN ('privacy', 'full-privacy')
  AND EXISTS (
    SELECT 1 FROM spotify_tracking_interruptions AS gap
    WHERE gap.user_id = import_jobs.user_id AND gap.started_at_ms <= history_import_source_ranges.last_ms
      AND (gap.ended_at_ms IS NULL OR gap.ended_at_ms >= history_import_source_ranges.first_ms)
  )
ORDER BY history_import_source_ranges.first_ms;

-- name: ListAdminSpotifyTrackingImportRanges :many
SELECT import_jobs.user_id, sqlc.embed(history_import_source_ranges) FROM import_jobs
JOIN history_import_source_ranges ON history_import_source_ranges.job_id = import_jobs.id
WHERE import_jobs.status = 'success'
  AND import_jobs.kind IN ('privacy', 'full-privacy')
  AND EXISTS (SELECT 1 FROM users AS actor WHERE actor.id = sqlc.arg(actor_id) AND actor.admin)
  AND EXISTS (
    SELECT 1 FROM spotify_tracking_interruptions AS gap
    WHERE gap.user_id = import_jobs.user_id AND gap.started_at_ms <= history_import_source_ranges.last_ms
      AND (gap.ended_at_ms IS NULL OR gap.ended_at_ms >= history_import_source_ranges.first_ms)
  )
ORDER BY import_jobs.user_id, history_import_source_ranges.first_ms;
