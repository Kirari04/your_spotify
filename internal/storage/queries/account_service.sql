-- name: GetAccountPreferences :one
SELECT users.display_name, users.share_token, sqlc.embed(user_settings),
       spotify_tracking.recorded_since_ms, spotify_tracking.last_checked_at_ms,
       COALESCE(spotify_tracking.interruption_count, 0) AS interruption_count
FROM users
JOIN user_settings ON user_settings.user_id = users.id
LEFT JOIN spotify_tracking ON spotify_tracking.user_id = users.id
WHERE users.id = ?;

-- name: RenameAccount :one
UPDATE users SET display_name = ? WHERE id = ? RETURNING display_name;

-- name: UpdateAccountShareToken :one
UPDATE users SET share_token = ? WHERE id = ? RETURNING share_token;

-- name: GetAdminInstanceSettings :one
SELECT instance_settings.* FROM instance_settings
WHERE id = 1 AND EXISTS (SELECT 1 FROM users WHERE users.id = sqlc.arg(actor_id) AND admin);

-- name: ListAdminAccountSummaries :many
SELECT users.id, users.display_name, users.admin, users.spotify_reauth_required,
    COALESCE(local_credentials.username, '') AS local_username,
    spotify_tracking.recorded_since_ms, spotify_tracking.last_checked_at_ms,
    COALESCE(spotify_tracking.interruption_count, 0) AS interruption_count
FROM users
LEFT JOIN local_credentials ON local_credentials.user_id = users.id
LEFT JOIN spotify_tracking ON spotify_tracking.user_id = users.id
WHERE EXISTS (SELECT 1 FROM users AS actor WHERE actor.id = sqlc.arg(actor_id) AND actor.admin)
ORDER BY users.id;

-- name: CountAdmins :one
SELECT COUNT(*) FROM users WHERE admin;

-- name: DeleteAccount :exec
DELETE FROM users WHERE id = ?;
