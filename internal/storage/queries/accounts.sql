-- name: CreateUser :one
INSERT INTO users (spotify_id, display_name, admin, spotify_reauth_required, share_token, first_listened_at_ms, last_import)
VALUES (?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = ?;

-- name: GetUserBySpotifyID :one
SELECT * FROM users WHERE spotify_id = ?;

-- name: GetUserByShareToken :one
SELECT * FROM users WHERE share_token = ?;

-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: ListUsers :many
SELECT * FROM users ORDER BY id;

-- name: SetUserDisplayName :exec
UPDATE users SET display_name = ? WHERE id = ?;

-- name: SetUserAdmin :exec
UPDATE users SET admin = ? WHERE id = ?;

-- name: SetUserShareToken :exec
UPDATE users SET share_token = ? WHERE id = ?;

-- name: SetUserLastImport :exec
UPDATE users SET last_import = ? WHERE id = ?;

-- name: SetSpotifyReauthRequired :exec
UPDATE users SET spotify_reauth_required = ? WHERE id = ?;

-- name: CreateDefaultUserSettings :exec
INSERT INTO user_settings (user_id) VALUES (?);

-- name: GetUserSettings :one
SELECT * FROM user_settings WHERE user_id = ?;

-- name: PutUserSettings :exec
UPDATE user_settings
SET history_line = ?, preferred_stats_period = ?, nb_elements = ?, metric_used = ?, dark_mode = ?,
    timezone = ?, date_format = ?, week_starts_on = ?
WHERE user_id = ?;

-- name: GetSpotifyCredentials :one
SELECT * FROM spotify_credentials WHERE user_id = ?;

-- name: GetSpotifyAuthorizedAt :one
SELECT authorized_at_ms FROM spotify_credentials WHERE user_id = ?;

-- name: PutSpotifyCredentials :one
INSERT INTO spotify_credentials (user_id, access_token, refresh_token, token_type, expires_at_ms, authorized_at_ms)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET
    access_token = excluded.access_token,
    refresh_token = excluded.refresh_token,
    token_type = excluded.token_type,
    expires_at_ms = excluded.expires_at_ms,
    authorized_at_ms = excluded.authorized_at_ms,
    revision = spotify_credentials.revision + 1
RETURNING *;

-- name: RefreshSpotifyCredentials :one
UPDATE spotify_credentials
SET access_token = sqlc.arg(access_token),
    refresh_token = COALESCE(sqlc.narg(refresh_token), refresh_token),
    token_type = sqlc.arg(token_type),
    expires_at_ms = sqlc.narg(expires_at_ms),
    revision = revision + 1
WHERE user_id = sqlc.arg(user_id) AND revision = sqlc.arg(expected_revision)
RETURNING *;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, expires_at_ms) VALUES (?, ?, ?);

-- name: GetSessionUser :one
SELECT users.* FROM sessions
JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = ? AND sessions.expires_at_ms > sqlc.arg(now_ms);

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = ?;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at_ms <= sqlc.arg(now_ms);

-- name: MarkSpotifyReauthRequiredIfCurrent :execrows
UPDATE users SET spotify_reauth_required = TRUE
WHERE users.id = sqlc.arg(user_id) AND EXISTS (
    SELECT 1 FROM spotify_credentials
    WHERE spotify_credentials.user_id = users.id AND revision = sqlc.arg(expected_revision)
);

-- name: SetEarlierFirstListen :exec
UPDATE users SET first_listened_at_ms = sqlc.arg(played_at_ms)
WHERE id = sqlc.arg(user_id) AND (first_listened_at_ms IS NULL OR first_listened_at_ms > sqlc.arg(played_at_ms));

-- name: SetSpotifyProfile :exec
UPDATE users
SET spotify_image_url = sqlc.arg(image_url), spotify_profile_checked_at_ms = sqlc.arg(checked_at_ms)
WHERE spotify_id = sqlc.arg(spotify_id);
