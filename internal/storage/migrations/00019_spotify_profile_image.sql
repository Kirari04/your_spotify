-- +goose Up
-- The Spotify profile picture shown for the account and when the profile was
-- last read. Without a check time, the collector reads the profile on its next
-- poll of the account.
ALTER TABLE users ADD COLUMN spotify_image_url TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN spotify_profile_checked_at_ms INTEGER;

-- +goose Down
ALTER TABLE users DROP COLUMN spotify_profile_checked_at_ms;
ALTER TABLE users DROP COLUMN spotify_image_url;
