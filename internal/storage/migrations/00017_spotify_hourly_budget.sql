-- +goose Up
-- A rolling-hour allowance spreads background Spotify requests across the day.
ALTER TABLE instance_settings
    ADD COLUMN spotify_hourly_budget INTEGER NOT NULL DEFAULT 300 CHECK (spotify_hourly_budget >= 0);

-- Attempts from every source in five-minute buckets, for the rolling hour.
CREATE TABLE spotify_recent_requests (
    bucket_ms INTEGER PRIMARY KEY CHECK (bucket_ms % 300000 = 0),
    count INTEGER NOT NULL CHECK (count > 0)
) WITHOUT ROWID;

-- Earlier attempts only have hourly totals. Place each total of the current
-- and previous hour in the last bucket it could belong to, but not after the
-- bucket of the upgrade, so it leaves the rolling hour no earlier than the
-- attempts themselves would.
INSERT INTO spotify_recent_requests (bucket_ms, count)
SELECT bucket_ms, SUM(count)
FROM (
    SELECT MIN(usage.hour_ms + 3300000, now.bucket_ms) AS bucket_ms, usage.count
    FROM spotify_usage AS usage,
         (SELECT (CAST(unixepoch('now') AS INTEGER) * 1000 / 300000) * 300000 AS bucket_ms) AS now
    WHERE usage.dimension = 'source' AND usage.count > 0
      AND usage.hour_ms >= (now.bucket_ms / 3600000) * 3600000 - 3600000
)
GROUP BY bucket_ms;

-- +goose Down
DROP TABLE spotify_recent_requests;
ALTER TABLE instance_settings DROP COLUMN spotify_hourly_budget;
