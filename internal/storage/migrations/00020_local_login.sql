-- +goose Up
-- Optional username and password sign-in for accounts created through Spotify.
-- Usernames are stored in lower case and compared without regard to case.
CREATE TABLE local_credentials (
    user_id INTEGER PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    username TEXT NOT NULL UNIQUE COLLATE NOCASE CHECK (username <> '' AND username = lower(username)),
    password_hash TEXT NOT NULL CHECK (password_hash <> ''),
    updated_at_ms INTEGER NOT NULL
);

-- Single-use password reset links. Only a digest of each token is stored.
CREATE TABLE password_reset_tokens (
    token_hash BLOB PRIMARY KEY NOT NULL CHECK (length(token_hash) = 32),
    user_id INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
    expires_at_ms INTEGER NOT NULL
) WITHOUT ROWID;

CREATE INDEX password_reset_tokens_user ON password_reset_tokens (user_id);

-- +goose Down
DROP TABLE password_reset_tokens;
DROP TABLE local_credentials;
