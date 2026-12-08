-- +goose Up
CREATE TABLE users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    spotify_id TEXT NOT NULL UNIQUE CHECK (spotify_id <> ''),
    display_name TEXT NOT NULL,
    admin BOOLEAN NOT NULL DEFAULT FALSE CHECK (admin IN (0, 1)),
    spotify_reauth_required BOOLEAN NOT NULL DEFAULT FALSE CHECK (spotify_reauth_required IN (0, 1)),
    share_token TEXT UNIQUE CHECK (share_token <> ''),
    first_listened_at_ms INTEGER,
    last_import TEXT
);

CREATE TABLE user_settings (
    user_id INTEGER PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    history_line BOOLEAN NOT NULL DEFAULT TRUE CHECK (history_line IN (0, 1)),
    preferred_stats_period TEXT NOT NULL DEFAULT 'day',
    nb_elements INTEGER NOT NULL DEFAULT 10 CHECK (nb_elements > 0),
    metric_used TEXT NOT NULL DEFAULT 'number' CHECK (metric_used IN ('number', 'duration')),
    dark_mode TEXT NOT NULL DEFAULT 'follow' CHECK (dark_mode IN ('follow', 'dark', 'light')),
    timezone TEXT,
    date_format TEXT NOT NULL DEFAULT 'default',
    week_starts_on INTEGER NOT NULL DEFAULT 1 CHECK (week_starts_on BETWEEN 0 AND 6)
);

CREATE TABLE spotify_credentials (
    user_id INTEGER PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    access_token TEXT,
    refresh_token TEXT,
    token_type TEXT NOT NULL DEFAULT 'Bearer',
    expires_at_ms INTEGER,
    authorized_at_ms INTEGER,
    revision INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE sessions (
    token_hash BLOB PRIMARY KEY NOT NULL CHECK (length(token_hash) = 32),
    user_id INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
    expires_at_ms INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TABLE artists (
    id INTEGER PRIMARY KEY,
    spotify_id TEXT NOT NULL UNIQUE CHECK (spotify_id <> ''),
    name TEXT NOT NULL,
    metadata_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(metadata_json))
);

CREATE TABLE albums (
    id INTEGER PRIMARY KEY,
    spotify_id TEXT NOT NULL UNIQUE CHECK (spotify_id <> ''),
    name TEXT NOT NULL,
    cover_url TEXT NOT NULL,
    metadata_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(metadata_json))
);

CREATE TABLE tracks (
    id INTEGER PRIMARY KEY,
    spotify_id TEXT NOT NULL UNIQUE CHECK (spotify_id <> ''),
    name TEXT NOT NULL,
    album_id INTEGER REFERENCES albums,
    duration_ms INTEGER NOT NULL CHECK (duration_ms BETWEEN 0 AND 4294967295),
    isrc TEXT CHECK (isrc <> '' AND isrc = upper(isrc) AND instr(isrc, '-') = 0),
    merged_into INTEGER REFERENCES tracks CHECK (merged_into <> id),
    metadata_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(metadata_json))
);

CREATE INDEX tracks_by_isrc ON tracks (isrc) WHERE isrc IS NOT NULL;
CREATE INDEX tracks_by_canonical ON tracks (merged_into) WHERE merged_into IS NOT NULL;

CREATE TABLE album_artists (
    album_id INTEGER NOT NULL REFERENCES albums ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position >= 0),
    artist_id INTEGER NOT NULL REFERENCES artists,
    PRIMARY KEY (album_id, position)
) WITHOUT ROWID;

CREATE TABLE track_artists (
    track_id INTEGER NOT NULL REFERENCES tracks ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position >= 0),
    artist_id INTEGER NOT NULL REFERENCES artists,
    PRIMARY KEY (track_id, position)
) WITHOUT ROWID;

CREATE TABLE user_blacklisted_artists (
    user_id INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
    artist_id INTEGER NOT NULL REFERENCES artists ON DELETE CASCADE,
    PRIMARY KEY (user_id, artist_id)
) WITHOUT ROWID;

CREATE TABLE listens (
    id INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
    track_id INTEGER NOT NULL REFERENCES tracks,
    original_track_id INTEGER NOT NULL REFERENCES tracks,
    album_id INTEGER REFERENCES albums,
    primary_artist_id INTEGER REFERENCES artists,
    played_at_ms INTEGER NOT NULL CHECK (played_at_ms BETWEEN -62135596800000 AND 253402300799999),
    duration_ms INTEGER NOT NULL CHECK (duration_ms BETWEEN 0 AND 4294967295),
    removed BOOLEAN NOT NULL DEFAULT FALSE CHECK (removed IN (0, 1)),
    artist_blacklisted BOOLEAN NOT NULL DEFAULT FALSE CHECK (artist_blacklisted IN (0, 1))
);

CREATE INDEX listens_visible_history ON listens (user_id, played_at_ms DESC, id DESC)
    WHERE removed = FALSE AND artist_blacklisted = FALSE;
CREATE INDEX listens_removed_history ON listens (user_id, played_at_ms DESC, id DESC)
    WHERE removed = TRUE;
CREATE INDEX listens_duplicate_lookup ON listens (user_id, track_id, played_at_ms);

CREATE TABLE listen_artists (
    listen_id INTEGER NOT NULL REFERENCES listens ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position >= 0),
    artist_id INTEGER NOT NULL REFERENCES artists,
    PRIMARY KEY (listen_id, position)
) WITHOUT ROWID;

CREATE TABLE import_jobs (
    id INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind <> ''),
    status TEXT NOT NULL CHECK (status <> ''),
    upload_path TEXT,
    total INTEGER CHECK (total >= 0),
    position INTEGER NOT NULL CHECK (position >= 0),
    checkpoint TEXT NOT NULL,
    metadata_json TEXT NOT NULL CHECK (json_valid(metadata_json)),
    retry_at_ms INTEGER,
    created_at_ms INTEGER NOT NULL,
    updated_at_ms INTEGER NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE migration_checkpoints (
    name TEXT PRIMARY KEY NOT NULL,
    position TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE instance_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    allow_registrations BOOLEAN NOT NULL DEFAULT TRUE CHECK (allow_registrations IN (0, 1)),
    allow_affinity BOOLEAN NOT NULL DEFAULT TRUE CHECK (allow_affinity IN (0, 1)),
    spotify_daily_budget INTEGER NOT NULL DEFAULT 4500 CHECK (spotify_daily_budget >= 0)
);

INSERT INTO instance_settings (id) VALUES (1);

CREATE TABLE spotify_block (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    kind TEXT NOT NULL CHECK (kind IN ('ban', 'quota')),
    until_ms INTEGER NOT NULL
);

CREATE TABLE spotify_usage (
    hour_ms INTEGER NOT NULL CHECK (hour_ms % 3600000 = 0),
    dimension TEXT NOT NULL CHECK (dimension IN ('source', 'outcome')),
    label TEXT NOT NULL,
    count INTEGER NOT NULL CHECK (count >= 0),
    PRIMARY KEY (hour_ms, dimension, label)
) WITHOUT ROWID;

CREATE TABLE spotify_limit_events (
    id INTEGER PRIMARY KEY,
    started_at_ms INTEGER NOT NULL,
    last_at_ms INTEGER NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('ban', 'quota', 'retried')),
    source TEXT NOT NULL,
    endpoint TEXT NOT NULL,
    count INTEGER NOT NULL CHECK (count > 0),
    gave_up INTEGER NOT NULL CHECK (gave_up BETWEEN 0 AND count),
    until_ms INTEGER,
    retry_after TEXT,
    body TEXT NOT NULL,
    metadata_json TEXT NOT NULL CHECK (json_valid(metadata_json))
);

-- +goose Down
DROP TABLE spotify_limit_events;
DROP TABLE spotify_usage;
DROP TABLE spotify_block;
DROP TABLE instance_settings;
DROP TABLE migration_checkpoints;
DROP TABLE import_jobs;
DROP TABLE listen_artists;
DROP TABLE listens;
DROP TABLE user_blacklisted_artists;
DROP TABLE track_artists;
DROP TABLE album_artists;
DROP TABLE tracks;
DROP TABLE albums;
DROP TABLE artists;
DROP TABLE sessions;
DROP TABLE spotify_credentials;
DROP TABLE user_settings;
DROP TABLE users;
