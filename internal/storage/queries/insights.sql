-- name: GetInsightVersion :one
SELECT
    CAST(COALESCE(history.version, 0) AS INTEGER) AS history_version,
    catalog.version AS catalog_version,
    settings.timezone, settings.week_starts_on, settings.metric_used, settings.nb_elements
FROM insight_catalog_version AS catalog
JOIN user_settings AS settings ON settings.user_id = sqlc.arg(user_id)
LEFT JOIN insight_history_versions AS history ON history.user_id = settings.user_id
WHERE catalog.id = 1;
