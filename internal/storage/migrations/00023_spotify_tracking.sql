-- +goose Up
CREATE TABLE spotify_tracking (
    user_id INTEGER PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    last_checked_at_ms INTEGER,
    interruption_count INTEGER NOT NULL DEFAULT 0,
    interruption_started_at_ms INTEGER,
    interruption_ended_at_ms INTEGER
);

-- +goose Down
DROP TABLE spotify_tracking;
