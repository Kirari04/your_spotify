-- +goose Up
-- History is complete from this time onward. The collector advances it when
-- older interruptions are pruned.
ALTER TABLE spotify_tracking ADD COLUMN recorded_since_ms INTEGER NOT NULL DEFAULT 0;

CREATE TABLE spotify_tracking_interruptions (
    id INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES spotify_tracking ON DELETE CASCADE,
    cause TEXT NOT NULL CHECK (cause IN ('authorization', 'collection', 'unknown')),
    started_at_ms INTEGER NOT NULL,
    ended_at_ms INTEGER CHECK (ended_at_ms IS NULL OR ended_at_ms >= started_at_ms)
);
CREATE INDEX spotify_tracking_interruptions_recent
    ON spotify_tracking_interruptions (user_id, started_at_ms DESC, id DESC);
CREATE UNIQUE INDEX spotify_tracking_interruptions_open
    ON spotify_tracking_interruptions (user_id) WHERE ended_at_ms IS NULL;

-- The original summary retained only the latest interruption and no cause.
INSERT INTO spotify_tracking_interruptions (user_id, cause, started_at_ms, ended_at_ms)
SELECT user_id, 'unknown', interruption_started_at_ms, interruption_ended_at_ms
FROM spotify_tracking
WHERE interruption_started_at_ms IS NOT NULL;

UPDATE spotify_tracking
SET recorded_since_ms = COALESCE(
    CASE WHEN interruption_count > 1 THEN interruption_started_at_ms END,
    MIN(last_checked_at_ms, interruption_started_at_ms),
    last_checked_at_ms,
    interruption_started_at_ms,
    CAST(unixepoch('subsec') * 1000 AS INTEGER)
);

ALTER TABLE spotify_tracking DROP COLUMN interruption_started_at_ms;
ALTER TABLE spotify_tracking DROP COLUMN interruption_ended_at_ms;

-- +goose Down
ALTER TABLE spotify_tracking ADD COLUMN interruption_started_at_ms INTEGER;
ALTER TABLE spotify_tracking ADD COLUMN interruption_ended_at_ms INTEGER;

UPDATE spotify_tracking
SET (interruption_started_at_ms, interruption_ended_at_ms) = (
    SELECT started_at_ms, ended_at_ms FROM spotify_tracking_interruptions
    WHERE spotify_tracking_interruptions.user_id = spotify_tracking.user_id
    ORDER BY started_at_ms DESC, id DESC
    LIMIT 1
);

DROP TABLE spotify_tracking_interruptions;
ALTER TABLE spotify_tracking DROP COLUMN recorded_since_ms;
