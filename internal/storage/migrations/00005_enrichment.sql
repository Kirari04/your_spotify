-- +goose Up
CREATE TABLE isrc_enrichment_job (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    owner_id INTEGER REFERENCES users ON DELETE SET NULL,
    lookup_state TEXT NOT NULL DEFAULT 'not-started'
        CHECK (lookup_state IN ('not-started', 'running', 'paused', 'reauth', 'user-missing', 'budget', 'rate-limited', 'retry')),
    retry_at_ms INTEGER,
    slowdown_ms INTEGER NOT NULL DEFAULT 3000 CHECK (slowdown_ms >= 0),
    lookup_revision INTEGER NOT NULL DEFAULT 0,
    applying BOOLEAN NOT NULL DEFAULT FALSE CHECK (applying IN (0, 1)),
    apply_after_isrc TEXT NOT NULL DEFAULT '',
    tracks_merged INTEGER NOT NULL DEFAULT 0,
    listens_repointed INTEGER NOT NULL DEFAULT 0,
    isrcs_stored INTEGER NOT NULL DEFAULT 0
);
INSERT INTO isrc_enrichment_job (id) VALUES (1);

CREATE TABLE isrc_enrichment_lookups (
    track_id INTEGER PRIMARY KEY REFERENCES tracks ON DELETE CASCADE,
    isrc TEXT CHECK (isrc <> '' AND isrc = upper(isrc) AND instr(isrc, '-') = 0),
    fetched_at_ms INTEGER NOT NULL
);
CREATE INDEX isrc_enrichment_lookups_by_code ON isrc_enrichment_lookups (isrc) WHERE isrc IS NOT NULL;
CREATE INDEX isrc_enrichment_unchecked_tracks ON tracks (id)
    WHERE isrc IS NULL AND merged_into IS NULL
      AND json_extract(metadata_json, '$.spotify_catalog_checked') IS NOT TRUE;
CREATE INDEX isrc_enrichment_canonical_tracks ON tracks (isrc)
    WHERE isrc IS NOT NULL AND merged_into IS NULL;
CREATE INDEX isrc_enrichment_listens_by_track ON listens (track_id);

-- Storing these separately lets catalog refreshes freely replace Spotify metadata.
CREATE TABLE musicbrainz_artist_genres (
    artist_id INTEGER PRIMARY KEY REFERENCES artists ON DELETE CASCADE,
    genres_json TEXT NOT NULL CHECK (json_valid(genres_json) AND json_type(genres_json) = 'array'),
    next_attempt_at_ms INTEGER
);

CREATE VIEW isrc_enrichment_candidates AS
SELECT id AS track_id, isrc, 0 AS pending FROM tracks
WHERE isrc IS NOT NULL AND merged_into IS NULL
UNION ALL
SELECT tracks.id AS track_id, lookup.isrc, 1 AS pending
FROM isrc_enrichment_lookups AS lookup JOIN tracks ON tracks.id = lookup.track_id
WHERE lookup.isrc IS NOT NULL AND tracks.isrc IS NULL AND tracks.merged_into IS NULL;

-- +goose Down
DROP VIEW isrc_enrichment_candidates;
DROP TABLE musicbrainz_artist_genres;
DROP INDEX isrc_enrichment_listens_by_track;
DROP INDEX isrc_enrichment_canonical_tracks;
DROP INDEX isrc_enrichment_unchecked_tracks;
DROP TABLE isrc_enrichment_lookups;
DROP TABLE isrc_enrichment_job;
