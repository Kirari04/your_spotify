-- +goose Up
CREATE TABLE history_import_source_ranges (
    job_id INTEGER NOT NULL REFERENCES import_jobs ON DELETE CASCADE,
    file_index INTEGER NOT NULL,
    first_ms INTEGER NOT NULL,
    last_ms INTEGER NOT NULL CHECK (last_ms >= first_ms),
    PRIMARY KEY (job_id, file_index)
) WITHOUT ROWID;

-- +goose Down
DROP TABLE history_import_source_ranges;
