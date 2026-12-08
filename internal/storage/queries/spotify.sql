-- name: GetInstanceSettings :one
SELECT * FROM instance_settings WHERE id = 1;

-- name: PutInstanceSettings :exec
UPDATE instance_settings
SET allow_registrations = ?, allow_affinity = ?, spotify_daily_budget = ?
WHERE id = 1;

-- name: PutSpotifyHourlyBudget :exec
UPDATE instance_settings SET spotify_hourly_budget = ? WHERE id = 1;

-- name: GetSpotifyBlock :one
SELECT kind, until_ms FROM spotify_block WHERE id = 1;

-- name: PutSpotifyBlock :exec
INSERT INTO spotify_block (id, kind, until_ms) VALUES (1, ?, ?)
ON CONFLICT (id) DO UPDATE SET kind = excluded.kind, until_ms = excluded.until_ms
WHERE excluded.until_ms >= spotify_block.until_ms;

-- name: DeleteExpiredSpotifyBlock :exec
DELETE FROM spotify_block WHERE id = 1 AND until_ms <= sqlc.arg(now_ms);

-- name: RecordSpotifyRequest :exec
INSERT INTO spotify_usage (hour_ms, dimension, label, count)
VALUES (sqlc.arg(hour_ms), 'source', sqlc.arg(source), 1),
       (sqlc.arg(hour_ms), 'outcome', sqlc.arg(outcome), 1)
ON CONFLICT (hour_ms, dimension, label) DO UPDATE SET count = count + excluded.count;

-- name: AddSpotifyUsage :exec
INSERT INTO spotify_usage (hour_ms, dimension, label, count) VALUES (?, ?, ?, ?)
ON CONFLICT (hour_ms, dimension, label) DO UPDATE SET count = count + excluded.count;

-- name: ListSpotifyUsage :many
SELECT * FROM spotify_usage WHERE hour_ms >= sqlc.arg(first_hour_ms) AND hour_ms < sqlc.arg(end_hour_ms)
ORDER BY hour_ms, dimension, label;

-- name: DeleteSpotifyUsageBefore :execrows
DELETE FROM spotify_usage WHERE hour_ms < sqlc.arg(first_hour_ms);

-- name: CreateSpotifyLimitEvent :one
INSERT INTO spotify_limit_events (
    started_at_ms, last_at_ms, kind, source, endpoint, count, gave_up, until_ms, retry_after, body, metadata_json
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: ListRecentSpotifyLimitEvents :many
SELECT * FROM spotify_limit_events ORDER BY started_at_ms DESC, id DESC LIMIT sqlc.arg(limit_count);

-- name: DeleteSpotifyLimitEventsBefore :execrows
DELETE FROM spotify_limit_events WHERE started_at_ms < sqlc.arg(before_ms);

-- name: ListSpotifyLimitEventsInRange :many
SELECT id, started_at_ms, last_at_ms, kind, source, until_ms, count, gave_up,
       CAST(substr(endpoint, 1, 200) AS TEXT) AS endpoint,
       CAST(COALESCE(substr(retry_after, 1, 100), '') AS TEXT) AS retry_after,
       CAST(CASE WHEN source = 'auth' THEN '' ELSE substr(body, 1, 500) END AS TEXT) AS body
FROM spotify_limit_events
WHERE started_at_ms >= sqlc.arg(from_ms) AND started_at_ms <= sqlc.arg(through_ms)
ORDER BY started_at_ms DESC, id DESC LIMIT 50;

-- name: RecordSpotifyRecentRequest :exec
INSERT INTO spotify_recent_requests (bucket_ms, count) VALUES (sqlc.arg(bucket_ms), 1)
ON CONFLICT (bucket_ms) DO UPDATE SET count = count + 1;

-- name: ListSpotifyRecentRequests :many
SELECT bucket_ms, count FROM spotify_recent_requests WHERE bucket_ms >= sqlc.arg(first_bucket_ms)
ORDER BY bucket_ms;

-- name: DeleteSpotifyRecentRequestsBefore :execrows
DELETE FROM spotify_recent_requests WHERE bucket_ms < sqlc.arg(first_bucket_ms);
