-- +goose Up
ALTER TABLE isrc_enrichment_job ADD COLUMN apply_completed_at_ms INTEGER;
CREATE INDEX spotify_limit_events_by_start ON spotify_limit_events (started_at_ms DESC, id DESC);

-- +goose Down
DROP INDEX spotify_limit_events_by_start;
ALTER TABLE isrc_enrichment_job DROP COLUMN apply_completed_at_ms;
