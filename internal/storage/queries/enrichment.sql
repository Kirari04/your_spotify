-- name: GetISRCEnrichmentJob :one
SELECT * FROM isrc_enrichment_job WHERE id = 1;

-- name: StartISRCEnrichmentLookup :exec
UPDATE isrc_enrichment_job
SET owner_id = sqlc.arg(owner_id), lookup_state = 'running', retry_at_ms = NULL, lookup_revision = lookup_revision + 1,
    provider_retry_attempts = CASE WHEN owner_id = sqlc.arg(owner_id) THEN provider_retry_attempts ELSE 0 END,
    provider_failure_streak = CASE WHEN owner_id = sqlc.arg(owner_id) THEN provider_failure_streak ELSE 0 END,
    provider_retry_track_id = CASE WHEN owner_id = sqlc.arg(owner_id) THEN provider_retry_track_id END
WHERE id = 1;

-- name: PauseISRCEnrichmentLookup :exec
UPDATE isrc_enrichment_job
SET lookup_state = 'paused', retry_at_ms = NULL, lookup_revision = lookup_revision + 1
WHERE id = 1 AND lookup_state IN ('running', 'budget', 'rate-limited', 'retry');

-- name: SetISRCEnrichmentLookupState :exec
UPDATE isrc_enrichment_job
SET lookup_state = sqlc.arg(lookup_state), retry_at_ms = sqlc.narg(retry_at_ms), slowdown_ms = sqlc.arg(slowdown_ms)
WHERE id = 1 AND lookup_revision = sqlc.arg(expected_revision);

-- name: SetISRCEnrichmentBudgetPause :exec
UPDATE isrc_enrichment_job
SET lookup_state = 'budget', retry_at_ms = sqlc.narg(retry_at_ms), budget_window = sqlc.arg(budget_window)
WHERE id = 1 AND lookup_revision = sqlc.arg(expected_revision);

-- name: SetISRCEnrichmentProviderRetry :exec
UPDATE isrc_enrichment_job
SET provider_retry_track_id = sqlc.narg(track_id), provider_retry_attempts = sqlc.arg(attempts),
    provider_failure_streak = sqlc.arg(failure_streak)
WHERE id = 1 AND lookup_revision = sqlc.arg(expected_revision);

-- name: ListISRCEnrichmentUncheckedTracks :many
SELECT tracks.id, tracks.spotify_id, CAST(COALESCE(lookup.attempts, 0) AS INTEGER) AS attempts
FROM tracks LEFT JOIN isrc_enrichment_lookups AS lookup ON lookup.track_id = tracks.id
WHERE tracks.isrc IS NULL AND tracks.merged_into IS NULL
  AND json_extract(tracks.metadata_json, '$.spotify_catalog_checked') IS NOT TRUE
  AND (lookup.track_id IS NULL OR lookup.retry_at_ms <= sqlc.arg(now_ms))
ORDER BY lookup.retry_at_ms, tracks.id LIMIT sqlc.arg(batch_size);

-- name: IsISRCEnrichmentTrackUnchecked :one
SELECT EXISTS (
    SELECT 1 FROM tracks WHERE id = sqlc.arg(track_id)
      AND isrc IS NULL AND merged_into IS NULL
      AND json_extract(metadata_json, '$.spotify_catalog_checked') IS NOT TRUE
      AND NOT EXISTS (
          SELECT 1 FROM isrc_enrichment_lookups WHERE track_id = tracks.id AND retry_at_ms IS NULL
      )
);

-- name: GetISRCEnrichmentProgress :one
SELECT
    (SELECT COUNT(*) FROM isrc_enrichment_lookups WHERE isrc IS NOT NULL) AS found,
    (SELECT COUNT(*) FROM isrc_enrichment_lookups WHERE isrc IS NULL AND retry_at_ms IS NULL) AS missing,
    (SELECT COUNT(*) FROM tracks
     WHERE isrc IS NULL AND merged_into IS NULL
       AND json_extract(metadata_json, '$.spotify_catalog_checked') IS NOT TRUE
       AND NOT EXISTS (
           SELECT 1 FROM isrc_enrichment_lookups WHERE track_id = tracks.id AND retry_at_ms IS NULL
       )) AS remaining;

-- name: RecordISRCEnrichmentLookup :exec
INSERT INTO isrc_enrichment_lookups (track_id, isrc, fetched_at_ms, attempts, retry_at_ms)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (track_id) DO UPDATE SET
    isrc = excluded.isrc, fetched_at_ms = excluded.fetched_at_ms,
    attempts = excluded.attempts, retry_at_ms = excluded.retry_at_ms
WHERE isrc_enrichment_lookups.retry_at_ms IS NOT NULL;

-- name: ListISRCEnrichmentCodes :many
-- Any code involving a pending result is eligible. Among stored codes, only
-- duplicate groups are eligible. Scan each index in order and combine the
-- first page of each, so finding one code never sorts the entire catalog.
WITH pending AS (
    SELECT lookup.isrc FROM isrc_enrichment_lookups AS lookup
    JOIN tracks ON tracks.id = lookup.track_id
    WHERE lookup.isrc > sqlc.arg(after_isrc) AND tracks.isrc IS NULL AND tracks.merged_into IS NULL
    GROUP BY lookup.isrc ORDER BY lookup.isrc LIMIT sqlc.arg(page_size)
), stored_duplicates AS (
    SELECT isrc FROM tracks
    WHERE merged_into IS NULL AND isrc > sqlc.arg(after_isrc)
      AND isrc <= COALESCE(
          (SELECT CASE WHEN COUNT(*) = sqlc.arg(page_size) THEN MAX(isrc) END FROM pending),
          (SELECT MAX(isrc) FROM tracks WHERE merged_into IS NULL AND isrc IS NOT NULL)
      )
    GROUP BY isrc HAVING COUNT(*) > 1
    ORDER BY isrc LIMIT sqlc.arg(page_size)
)
SELECT CAST(isrc AS TEXT) AS code FROM pending
UNION
SELECT CAST(isrc AS TEXT) AS code FROM stored_duplicates
ORDER BY code LIMIT sqlc.arg(page_size);

-- name: ListISRCEnrichmentPlanTracks :many
WITH group_tracks AS (
SELECT tracks.id, tracks.spotify_id, tracks.name, candidates.pending,
       CAST(COALESCE(albums.name, '') AS TEXT) AS album,
       CAST(COALESCE(albums.cover_url, '') AS TEXT) AS cover_url,
       CAST(COALESCE(artists.name, '') AS TEXT) AS artist,
       (SELECT COUNT(*) FROM listens WHERE listens.track_id = tracks.id) AS plays
FROM isrc_enrichment_candidates AS candidates
JOIN tracks ON tracks.id = candidates.track_id
LEFT JOIN albums ON albums.id = tracks.album_id
LEFT JOIN track_artists ON track_artists.track_id = tracks.id AND track_artists.position = 0
LEFT JOIN artists ON artists.id = track_artists.artist_id
WHERE candidates.isrc = sqlc.arg(code)
)
SELECT *, COUNT(*) OVER () AS group_size, CAST(SUM(plays) OVER () AS INTEGER) AS group_plays
FROM group_tracks
ORDER BY plays DESC, id
LIMIT sqlc.arg(track_limit);

-- name: StoreISRCEnrichmentCode :execrows
UPDATE tracks SET isrc = sqlc.arg(isrc) WHERE id = sqlc.arg(track_id) AND isrc IS NULL AND merged_into IS NULL;

-- name: StartISRCEnrichmentApply :execrows
UPDATE isrc_enrichment_job
SET applying = TRUE, apply_completed_at_ms = NULL, apply_after_isrc = '', tracks_merged = 0, listens_repointed = 0, isrcs_stored = 0
WHERE id = 1 AND applying = FALSE;

-- name: AdvanceISRCEnrichmentApply :exec
UPDATE isrc_enrichment_job
SET apply_after_isrc = sqlc.arg(after_isrc), tracks_merged = tracks_merged + sqlc.arg(merged),
    listens_repointed = listens_repointed + sqlc.arg(repointed), isrcs_stored = isrcs_stored + sqlc.arg(stored)
WHERE id = 1;

-- name: FinishISRCEnrichmentApply :exec
UPDATE isrc_enrichment_job SET applying = FALSE, apply_completed_at_ms = sqlc.arg(completed_at_ms) WHERE id = 1;

-- name: ListMusicBrainzEnrichmentArtists :many
SELECT artists.id, artists.spotify_id FROM artists
LEFT JOIN musicbrainz_artist_genres AS mb ON mb.artist_id = artists.id
WHERE mb.artist_id IS NULL OR mb.next_attempt_at_ms <= sqlc.arg(now_ms)
ORDER BY artists.id LIMIT sqlc.arg(batch_size);

-- name: PutMusicBrainzEnrichmentGenres :exec
INSERT INTO musicbrainz_artist_genres (artist_id, genres_json, next_attempt_at_ms)
SELECT artists.id, sqlc.arg(genres_json), sqlc.narg(next_attempt_at_ms)
FROM artists WHERE artists.id = sqlc.arg(artist_id) AND artists.spotify_id = sqlc.arg(spotify_id)
ON CONFLICT (artist_id) DO UPDATE SET genres_json = excluded.genres_json, next_attempt_at_ms = excluded.next_attempt_at_ms;

-- name: GetEnrichmentArtistGenres :one
SELECT CAST(CASE
   WHEN json_array_length(artists.metadata_json, '$.genres') > 0 THEN json_extract(artists.metadata_json, '$.genres')
   ELSE COALESCE(mb.genres_json, '[]')
END AS TEXT) AS genres_json
FROM artists LEFT JOIN musicbrainz_artist_genres AS mb ON mb.artist_id = artists.id
WHERE artists.spotify_id = ?;
