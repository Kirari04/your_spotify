-- +goose Up
ALTER TABLE isrc_enrichment_job ADD COLUMN provider_retry_track_id INTEGER REFERENCES tracks(id) ON DELETE SET NULL;
ALTER TABLE isrc_enrichment_job ADD COLUMN provider_retry_attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE isrc_enrichment_job ADD COLUMN provider_failure_streak INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE isrc_enrichment_job DROP COLUMN provider_failure_streak;
ALTER TABLE isrc_enrichment_job DROP COLUMN provider_retry_attempts;
ALTER TABLE isrc_enrichment_job DROP COLUMN provider_retry_track_id;
