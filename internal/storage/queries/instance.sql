-- name: GetInstanceCounts :one
SELECT
    CAST((SELECT COUNT(*) FROM listens) AS INTEGER) AS listens,
    CAST((SELECT COUNT(*) FROM artists) AS INTEGER) AS artists,
    CAST((SELECT COUNT(*) FROM musicbrainz_artist_genres) AS INTEGER) AS musicbrainz_checked;

-- name: CountImportJobsByStatus :many
SELECT status, COUNT(*) AS jobs FROM import_jobs GROUP BY status ORDER BY status;
