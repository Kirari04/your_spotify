-- name: GetLocalCredentials :one
SELECT * FROM local_credentials WHERE user_id = ?;

-- name: GetLocalCredentialsByUsername :one
SELECT * FROM local_credentials WHERE username = sqlc.arg(username);

-- name: PutLocalCredentials :exec
INSERT INTO local_credentials (user_id, username, password_hash, updated_at_ms)
VALUES (?, ?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET
    username = excluded.username,
    password_hash = excluded.password_hash,
    updated_at_ms = excluded.updated_at_ms;

-- name: DeleteUserSessions :execrows
DELETE FROM sessions WHERE user_id = ?;

-- name: DeleteOtherUserSessions :execrows
DELETE FROM sessions WHERE user_id = sqlc.arg(user_id) AND token_hash <> sqlc.arg(keep_token_hash);

-- name: CreatePasswordResetToken :exec
INSERT INTO password_reset_tokens (token_hash, user_id, expires_at_ms) VALUES (?, ?, ?);

-- name: GetPasswordResetToken :one
SELECT * FROM password_reset_tokens WHERE token_hash = ? AND expires_at_ms > sqlc.arg(now_ms);

-- name: DeleteUserPasswordResetTokens :execrows
DELETE FROM password_reset_tokens WHERE user_id = ?;

-- name: DeleteExpiredPasswordResetTokens :execrows
DELETE FROM password_reset_tokens WHERE expires_at_ms <= sqlc.arg(now_ms);

-- name: ListLocalLoginAccounts :many
SELECT users.id, users.spotify_id, users.display_name, users.admin,
    COALESCE(local_credentials.username, '') AS username
FROM users
LEFT JOIN local_credentials ON local_credentials.user_id = users.id
ORDER BY users.id;
