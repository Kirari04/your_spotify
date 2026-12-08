-- +goose Up
CREATE TABLE mongo_source_records (
    collection TEXT NOT NULL,
    source_id TEXT NOT NULL,
    destination_id INTEGER,
    details_json TEXT NOT NULL CHECK (json_valid(details_json)),
    issues_json TEXT NOT NULL CHECK (json_valid(issues_json)),
    PRIMARY KEY (collection, source_id),
    UNIQUE (collection, destination_id)
) WITHOUT ROWID;

-- Some legacy listens were hidden from overall stats solely by the presence
-- of blacklistedBy. Keep that state independent of the two editable flags.
ALTER TABLE listens ADD COLUMN legacy_hidden BOOLEAN NOT NULL DEFAULT FALSE CHECK (legacy_hidden IN (0, 1));
DROP INDEX listens_visible_history;
CREATE INDEX listens_visible_history ON listens (user_id, played_at_ms DESC, id DESC)
    WHERE removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE;

-- +goose Down
DROP INDEX listens_visible_history;
ALTER TABLE listens DROP COLUMN legacy_hidden;
CREATE INDEX listens_visible_history ON listens (user_id, played_at_ms DESC, id DESC)
    WHERE removed = FALSE AND artist_blacklisted = FALSE;
DROP TABLE mongo_source_records;
