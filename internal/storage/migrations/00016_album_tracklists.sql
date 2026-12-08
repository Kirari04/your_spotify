-- +goose Up
CREATE TABLE album_tracklists (
    album_id INTEGER PRIMARY KEY REFERENCES albums ON DELETE CASCADE,
    entries_json TEXT NOT NULL CHECK (json_valid(entries_json) AND json_type(entries_json) = 'array'),
    fetched_at_ms INTEGER NOT NULL,
    source_id TEXT NOT NULL
);
CREATE INDEX track_artists_album_match ON track_artists (artist_id, track_id) WHERE position = 0;

-- Earlier rewrites kept the original lists in migration records.
INSERT INTO album_tracklists (album_id, entries_json, fetched_at_ms, source_id)
SELECT album_id, entries_json, fetched_at_ms, source_id
FROM (
    SELECT albums.id AS album_id, COALESCE(json_extract(records.details_json, '$.Entries'), '[]') AS entries_json,
           COALESCE(CAST(unixepoch(json_extract(records.details_json, '$.FetchedAt'), 'subsec') * 1000 AS INTEGER), 0) AS fetched_at_ms,
           records.source_id,
           ROW_NUMBER() OVER (PARTITION BY albums.id ORDER BY
               unixepoch(json_extract(records.details_json, '$.FetchedAt'), 'subsec') DESC,
               records.source_id DESC) AS position
    FROM mongo_source_records AS records
    JOIN albums ON albums.spotify_id = json_extract(records.details_json, '$.AlbumID')
    WHERE records.collection = 'albumtracklists' AND json_type(records.details_json, '$.Entries') IN ('array', 'null')
)
WHERE position = 1;

-- +goose Down
DROP INDEX track_artists_album_match;
DROP TABLE album_tracklists;
