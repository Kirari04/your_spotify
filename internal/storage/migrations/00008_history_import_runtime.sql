-- +goose Up
CREATE INDEX history_import_jobs_by_upload ON import_jobs (upload_path) WHERE upload_path IS NOT NULL;

-- +goose Down
DROP INDEX history_import_jobs_by_upload;
