-- name: StartAccountOnboarding :exec
INSERT INTO account_onboarding (user_id, getting_started_pending, stats_hint_pending)
VALUES (?, TRUE, TRUE);

-- name: GetAccountOnboarding :one
SELECT * FROM account_onboarding WHERE user_id = ?;

-- name: FinishGettingStarted :exec
UPDATE account_onboarding SET getting_started_pending = FALSE WHERE user_id = ?;

-- name: FinishStatsHint :exec
UPDATE account_onboarding SET stats_hint_pending = FALSE WHERE user_id = ?;

-- name: FinishHistoryReady :exec
UPDATE account_onboarding SET history_ready_state = 'seen'
WHERE user_id = ? AND history_ready_state = 'pending';

-- name: TrackImportJobListen :exec
INSERT INTO import_job_listens (job_id, listen_id) VALUES (?, ?)
ON CONFLICT DO NOTHING;

-- name: GetImportJobVisibleListens :one
-- Plays the import inserted that are still visible now.
SELECT COUNT(*) AS added, CAST(COALESCE(MIN(listens.played_at_ms), 0) AS INTEGER) AS oldest_ms
FROM import_job_listens
JOIN listens ON listens.id = import_job_listens.listen_id
WHERE import_job_listens.job_id = ?
  AND listens.removed = FALSE AND listens.artist_blacklisted = FALSE AND listens.legacy_hidden = FALSE;

-- name: DeleteImportJobListens :exec
DELETE FROM import_job_listens WHERE job_id = ?;

-- name: MarkLegacyHistoryReadySeen :exec
-- A finished import carried over from the legacy app counts as history the
-- account has already seen arrive.
INSERT INTO account_onboarding (user_id, history_ready_state) VALUES (?, 'seen')
ON CONFLICT (user_id) DO UPDATE SET history_ready_state = 'seen'
WHERE account_onboarding.history_ready_state = 'eligible';

-- name: MarkHistoryReady :execrows
-- Only the first import that adds visible plays starts the welcome.
INSERT INTO account_onboarding (user_id, history_ready_state, history_ready_added, history_ready_oldest_ms, history_ready_at_ms)
VALUES (sqlc.arg(user_id), 'pending', sqlc.arg(added), sqlc.arg(oldest_ms), sqlc.arg(at_ms))
ON CONFLICT (user_id) DO UPDATE SET
    history_ready_state = 'pending',
    history_ready_added = excluded.history_ready_added,
    history_ready_oldest_ms = excluded.history_ready_oldest_ms,
    history_ready_at_ms = excluded.history_ready_at_ms
WHERE account_onboarding.history_ready_state = 'eligible';
