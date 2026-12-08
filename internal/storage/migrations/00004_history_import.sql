-- +goose Up
CREATE INDEX history_import_jobs_by_owner ON import_jobs (user_id, id DESC)
    WHERE kind IN ('privacy', 'full-privacy');
CREATE INDEX listens_import_by_time ON listens (user_id, played_at_ms DESC, id DESC);
CREATE INDEX listens_import_by_original ON listens (user_id, original_track_id, played_at_ms);

-- A marker survives job deletion so later imports can distinguish these plays.
CREATE TABLE history_imported_listens (
    listen_id INTEGER PRIMARY KEY REFERENCES listens ON DELETE CASCADE
);

CREATE TABLE history_import_plan_parts (
    job_id INTEGER NOT NULL REFERENCES import_jobs ON DELETE CASCADE,
    part INTEGER NOT NULL,
    payload TEXT NOT NULL CHECK (json_valid(payload)),
    PRIMARY KEY (job_id, part)
) WITHOUT ROWID;

CREATE TABLE history_import_resolutions (
    job_id INTEGER NOT NULL REFERENCES import_jobs ON DELETE CASCADE,
    track_id TEXT NOT NULL,
    title TEXT NOT NULL,
    artist TEXT NOT NULL,
    track_json TEXT NOT NULL CHECK (json_valid(track_json)),
    prepared BOOLEAN NOT NULL CHECK (prepared IN (0, 1)),
    PRIMARY KEY (job_id, track_id, title, artist)
) WITHOUT ROWID;

CREATE TABLE history_import_catalog (
    job_id INTEGER NOT NULL REFERENCES import_jobs ON DELETE CASCADE,
    track_id TEXT NOT NULL,
    payload TEXT NOT NULL CHECK (json_valid(payload)),
    PRIMARY KEY (job_id, track_id)
) WITHOUT ROWID;

-- +goose Down
DROP TABLE history_import_catalog;
DROP TABLE history_import_resolutions;
DROP TABLE history_import_plan_parts;
DROP TABLE history_imported_listens;
DROP INDEX listens_import_by_original;
DROP INDEX listens_import_by_time;
DROP INDEX history_import_jobs_by_owner;
