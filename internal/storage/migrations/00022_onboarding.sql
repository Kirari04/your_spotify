-- +goose Up
-- Automatic onboarding progress per account, independent of the browser and
-- the sign-in method. An account without a row has nothing pending and is
-- still eligible for the post-import welcome.
--
-- history_ready_state:
--   eligible  no finished import has added visible plays yet
--   pending   an import added visible plays and the welcome is not seen yet
--   seen      the welcome was shown or dismissed
--
-- history_ready_at_ms is set when a finished import recorded the counts. When
-- it is NULL, the counts describe every visible imported play the account
-- had when this was first recorded, not a single import.
CREATE TABLE account_onboarding (
    user_id INTEGER PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    getting_started_pending BOOLEAN NOT NULL DEFAULT FALSE CHECK (getting_started_pending IN (0, 1)),
    stats_hint_pending BOOLEAN NOT NULL DEFAULT FALSE CHECK (stats_hint_pending IN (0, 1)),
    history_ready_state TEXT NOT NULL DEFAULT 'eligible'
        CHECK (history_ready_state IN ('eligible', 'pending', 'seen')),
    history_ready_added INTEGER CHECK (history_ready_added > 0),
    history_ready_oldest_ms INTEGER,
    history_ready_at_ms INTEGER
);

-- Plays an unfinished import inserted, written with its checkpoint. The rows
-- are dropped when the import succeeds or is removed. When it succeeds, the
-- plays still visible at that moment decide the welcome.
CREATE TABLE import_job_listens (
    job_id INTEGER NOT NULL REFERENCES import_jobs ON DELETE CASCADE,
    listen_id INTEGER NOT NULL REFERENCES listens ON DELETE CASCADE,
    PRIMARY KEY (job_id, listen_id)
) WITHOUT ROWID;
CREATE INDEX import_job_listens_by_listen ON import_job_listens (listen_id);

-- Existing accounts skip the automatic getting-started flow. Imported plays
-- were not linked to their import before this migration, so an account
-- counts as having seen its history arrive only when it also has a finished
-- (success) history import: either visible plays marked as imported, or a
-- finished import carried over from the legacy app, whose plays carry no
-- import marker. Plays from partial, failed or cleared imports alone keep
-- the account eligible. Imports still running when this migration applies
-- only track the plays they insert from now on.
INSERT INTO account_onboarding (user_id, history_ready_state, history_ready_added, history_ready_oldest_ms)
SELECT users.id,
       CASE WHEN finished.user_id IS NOT NULL AND (imported.user_id IS NOT NULL OR finished.legacy)
            THEN 'seen' ELSE 'eligible' END,
       CASE WHEN finished.user_id IS NOT NULL THEN imported.added END,
       CASE WHEN finished.user_id IS NOT NULL THEN imported.oldest_ms END
FROM users
LEFT JOIN (
    SELECT user_id, MAX(json_type(metadata_json, '$.legacy_migration') IS NOT NULL) AS legacy
    FROM import_jobs
    WHERE status = 'success' AND kind IN ('privacy', 'full-privacy')
    GROUP BY user_id
) AS finished ON finished.user_id = users.id
LEFT JOIN (
    SELECT listens.user_id, COUNT(*) AS added, MIN(listens.played_at_ms) AS oldest_ms
    FROM history_imported_listens
    JOIN listens ON listens.id = history_imported_listens.listen_id
    WHERE listens.removed = FALSE AND listens.artist_blacklisted = FALSE AND listens.legacy_hidden = FALSE
    GROUP BY listens.user_id
) AS imported ON imported.user_id = users.id;

-- +goose Down
DROP TABLE import_job_listens;
DROP TABLE account_onboarding;
