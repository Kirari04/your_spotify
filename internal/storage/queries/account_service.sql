-- name: GetAccountPreferences :one
SELECT users.display_name, users.share_token, sqlc.embed(user_settings)
FROM users
JOIN user_settings ON user_settings.user_id = users.id
WHERE users.id = ?;

-- name: RenameAccount :one
UPDATE users SET display_name = ? WHERE id = ? RETURNING display_name;

-- name: UpdateAccountShareToken :one
UPDATE users SET share_token = ? WHERE id = ? RETURNING share_token;

-- name: GetAdminInstanceSettings :one
SELECT instance_settings.* FROM instance_settings
WHERE id = 1 AND EXISTS (SELECT 1 FROM users WHERE users.id = sqlc.arg(actor_id) AND admin);

-- name: ListAdminAccountSummaries :many
SELECT id, display_name, admin, spotify_reauth_required FROM users
WHERE EXISTS (SELECT 1 FROM users AS actor WHERE actor.id = sqlc.arg(actor_id) AND actor.admin)
ORDER BY id;

-- name: CountAdmins :one
SELECT COUNT(*) FROM users WHERE admin;

-- name: DeleteAccount :exec
DELETE FROM users WHERE id = ?;
