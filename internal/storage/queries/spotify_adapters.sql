-- name: GetSpotifyAccountCredentials :one
-- Read the account flag and credential revision from the same snapshot.
SELECT users.id AS user_id, users.spotify_reauth_required,
       spotify_credentials.access_token, spotify_credentials.refresh_token,
       CAST(COALESCE(spotify_credentials.token_type, 'Bearer') AS TEXT) AS token_type,
       spotify_credentials.expires_at_ms, spotify_credentials.authorized_at_ms,
       CAST(COALESCE(spotify_credentials.revision, 0) AS INTEGER) AS revision
FROM users
LEFT JOIN spotify_credentials ON spotify_credentials.user_id = users.id
WHERE users.spotify_id = ?;

-- name: CountSpotifyReauthorization :one
SELECT COUNT(*) FILTER (WHERE users.spotify_reauth_required) AS reauth_required,
       COUNT(spotify_credentials.user_id) FILTER (WHERE NOT users.spotify_reauth_required) AS reauth_due
FROM users
LEFT JOIN spotify_credentials ON spotify_credentials.user_id = users.id
    AND spotify_credentials.authorized_at_ms <= sqlc.arg(authorized_before_ms);
