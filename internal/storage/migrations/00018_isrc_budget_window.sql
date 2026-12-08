-- +goose Up
-- The request limit that paused the ISRC lookup, so it can resume before its
-- retry time once that limit has room again. Pauses recorded earlier have no
-- window and resume early only when both limits have room.
ALTER TABLE isrc_enrichment_job
    ADD COLUMN budget_window TEXT NOT NULL DEFAULT '' CHECK (budget_window IN ('', 'daily', 'hourly'));

-- +goose Down
ALTER TABLE isrc_enrichment_job DROP COLUMN budget_window;
