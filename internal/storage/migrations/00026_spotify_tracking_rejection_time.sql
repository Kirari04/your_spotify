-- +goose Up
ALTER TABLE spotify_tracking ADD COLUMN last_rejected_at_ms INTEGER;

-- +goose Down
ALTER TABLE spotify_tracking DROP COLUMN last_rejected_at_ms;
