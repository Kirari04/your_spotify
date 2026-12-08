-- name: CreateImportJob :one
INSERT INTO import_jobs (
    user_id, kind, status, upload_path, total, position, checkpoint, metadata_json, retry_at_ms, created_at_ms, updated_at_ms
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetImportJob :one
SELECT * FROM import_jobs WHERE id = ?;

-- name: ListUserImportJobs :many
SELECT * FROM import_jobs WHERE user_id = ? ORDER BY id DESC;

-- name: ListImportJobsByStatus :many
SELECT * FROM import_jobs WHERE status = ? ORDER BY id;

-- name: UpdateImportJob :one
UPDATE import_jobs
SET status = sqlc.arg(status), total = sqlc.narg(total), position = sqlc.arg(position),
    checkpoint = sqlc.arg(checkpoint), metadata_json = sqlc.arg(metadata_json),
    retry_at_ms = sqlc.narg(retry_at_ms), updated_at_ms = sqlc.arg(now_ms), revision = revision + 1
WHERE id = sqlc.arg(id) AND revision = sqlc.arg(expected_revision)
RETURNING *;

-- name: GetMigrationCheckpoint :one
SELECT position FROM migration_checkpoints WHERE name = ?;

-- name: PutMigrationCheckpoint :exec
INSERT INTO migration_checkpoints (name, position) VALUES (?, ?)
ON CONFLICT (name) DO UPDATE SET position = excluded.position;
