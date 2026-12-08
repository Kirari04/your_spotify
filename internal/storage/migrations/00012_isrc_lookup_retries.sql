-- +goose Up
ALTER TABLE isrc_enrichment_lookups ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE isrc_enrichment_lookups ADD COLUMN retry_at_ms INTEGER;

-- +goose Down
DELETE FROM isrc_enrichment_lookups WHERE retry_at_ms IS NOT NULL;
ALTER TABLE isrc_enrichment_lookups DROP COLUMN retry_at_ms;
ALTER TABLE isrc_enrichment_lookups DROP COLUMN attempts;
