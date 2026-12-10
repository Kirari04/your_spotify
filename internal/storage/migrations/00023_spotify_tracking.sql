-- +goose Up
CREATE TABLE spotify_tracking (
    user_id INTEGER PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    -- Older interruptions are pruned. The retained history is complete from this point.
    recorded_since_ms INTEGER NOT NULL,
    last_checked_at_ms INTEGER,
    last_rejected_at_ms INTEGER,
    interruption_count INTEGER NOT NULL DEFAULT 0 CHECK (interruption_count >= 0)
);

CREATE TABLE spotify_tracking_interruptions (
    id INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES spotify_tracking ON DELETE CASCADE,
    cause TEXT NOT NULL CHECK (cause IN ('authorization', 'collection')),
    started_at_ms INTEGER NOT NULL,
    ended_at_ms INTEGER CHECK (ended_at_ms IS NULL OR ended_at_ms >= started_at_ms)
);
CREATE INDEX spotify_tracking_interruptions_recent
    ON spotify_tracking_interruptions (user_id, started_at_ms DESC, id DESC);
CREATE UNIQUE INDEX spotify_tracking_interruptions_open
    ON spotify_tracking_interruptions (user_id) WHERE ended_at_ms IS NULL;

CREATE TABLE history_import_source_ranges (
    job_id INTEGER NOT NULL REFERENCES import_jobs ON DELETE CASCADE,
    file_index INTEGER NOT NULL CHECK (file_index >= 0),
    first_ms INTEGER NOT NULL,
    last_ms INTEGER NOT NULL CHECK (last_ms >= first_ms),
    PRIMARY KEY (job_id, file_index)
) WITHOUT ROWID;

-- +goose Down
DROP TABLE history_import_source_ranges;
DROP TABLE spotify_tracking_interruptions;
DROP TABLE spotify_tracking;
