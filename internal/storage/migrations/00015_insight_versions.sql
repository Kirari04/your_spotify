-- +goose Up

CREATE TABLE insight_history_versions (
    user_id INTEGER PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    version INTEGER NOT NULL
);
CREATE TABLE insight_catalog_version (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    version INTEGER NOT NULL
);
INSERT INTO insight_catalog_version VALUES (1, 0);

-- +goose StatementBegin
CREATE TRIGGER insight_listens_insert AFTER INSERT ON listens
WHEN NEW.removed = FALSE AND NEW.artist_blacklisted = FALSE AND NEW.legacy_hidden = FALSE
BEGIN
    INSERT INTO insight_history_versions (user_id, version)
    SELECT id, 1 FROM users WHERE id IN (NEW.user_id)
    ON CONFLICT (user_id) DO UPDATE SET version = version + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_listens_delete AFTER DELETE ON listens
WHEN OLD.removed = FALSE AND OLD.artist_blacklisted = FALSE AND OLD.legacy_hidden = FALSE
BEGIN
    INSERT INTO insight_history_versions (user_id, version)
    SELECT id, 1 FROM users WHERE id IN (OLD.user_id)
    ON CONFLICT (user_id) DO UPDATE SET version = version + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_listens_update AFTER UPDATE OF user_id, track_id, album_id, primary_artist_id, played_at_ms, duration_ms, removed, artist_blacklisted, legacy_hidden ON listens
WHEN ((OLD.removed = FALSE AND OLD.artist_blacklisted = FALSE AND OLD.legacy_hidden = FALSE)
   OR (NEW.removed = FALSE AND NEW.artist_blacklisted = FALSE AND NEW.legacy_hidden = FALSE))
 AND (NEW.user_id IS NOT OLD.user_id
      OR NEW.track_id IS NOT OLD.track_id
      OR NEW.album_id IS NOT OLD.album_id
      OR NEW.primary_artist_id IS NOT OLD.primary_artist_id
      OR NEW.played_at_ms IS NOT OLD.played_at_ms
      OR NEW.duration_ms IS NOT OLD.duration_ms
      OR NEW.removed IS NOT OLD.removed
      OR NEW.artist_blacklisted IS NOT OLD.artist_blacklisted
      OR NEW.legacy_hidden IS NOT OLD.legacy_hidden)
BEGIN
    INSERT INTO insight_history_versions (user_id, version)
    SELECT id, 1 FROM users WHERE id IN (OLD.user_id, NEW.user_id)
    ON CONFLICT (user_id) DO UPDATE SET version = version + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_listen_artists_insert AFTER INSERT ON listen_artists
BEGIN
    INSERT INTO insight_history_versions (user_id, version)
    SELECT id, 1 FROM users WHERE id IN (SELECT user_id FROM listens WHERE id IN (NEW.listen_id)
       AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE)
    ON CONFLICT (user_id) DO UPDATE SET version = version + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_listen_artists_delete AFTER DELETE ON listen_artists
BEGIN
    INSERT INTO insight_history_versions (user_id, version)
    SELECT id, 1 FROM users WHERE id IN (SELECT user_id FROM listens WHERE id IN (OLD.listen_id)
       AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE)
    ON CONFLICT (user_id) DO UPDATE SET version = version + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_listen_artists_update AFTER UPDATE OF listen_id, position, artist_id ON listen_artists
BEGIN
    INSERT INTO insight_history_versions (user_id, version)
    SELECT id, 1 FROM users WHERE id IN (SELECT user_id FROM listens WHERE id IN (NEW.listen_id, OLD.listen_id)
       AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE)
    ON CONFLICT (user_id) DO UPDATE SET version = version + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_tracks_update AFTER UPDATE OF spotify_id, name, album_id, duration_ms, merged_into, metadata_json ON tracks
WHEN NEW.spotify_id IS NOT OLD.spotify_id
  OR NEW.name IS NOT OLD.name
  OR NEW.album_id IS NOT OLD.album_id
  OR NEW.duration_ms IS NOT OLD.duration_ms
  OR NEW.merged_into IS NOT OLD.merged_into
  OR NEW.metadata_json IS NOT OLD.metadata_json
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_tracks_delete AFTER DELETE ON tracks
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_albums_update AFTER UPDATE OF spotify_id, name, cover_url, metadata_json ON albums
WHEN NEW.spotify_id IS NOT OLD.spotify_id
  OR NEW.name IS NOT OLD.name
  OR NEW.cover_url IS NOT OLD.cover_url
  OR NEW.metadata_json IS NOT OLD.metadata_json
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_albums_delete AFTER DELETE ON albums
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_artists_update AFTER UPDATE OF spotify_id, name, metadata_json ON artists
WHEN NEW.spotify_id IS NOT OLD.spotify_id
  OR NEW.name IS NOT OLD.name
  OR NEW.metadata_json IS NOT OLD.metadata_json
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_artists_delete AFTER DELETE ON artists
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_track_artists_update AFTER UPDATE OF track_id, position, artist_id ON track_artists
WHEN NEW.track_id IS NOT OLD.track_id
  OR NEW.position IS NOT OLD.position
  OR NEW.artist_id IS NOT OLD.artist_id
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_track_artists_delete AFTER DELETE ON track_artists
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_track_artists_insert AFTER INSERT ON track_artists
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_album_artists_update AFTER UPDATE OF album_id, position, artist_id ON album_artists
WHEN NEW.album_id IS NOT OLD.album_id
  OR NEW.position IS NOT OLD.position
  OR NEW.artist_id IS NOT OLD.artist_id
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_album_artists_delete AFTER DELETE ON album_artists
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_album_artists_insert AFTER INSERT ON album_artists
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_musicbrainz_artist_genres_update AFTER UPDATE OF artist_id, genres_json ON musicbrainz_artist_genres
WHEN NEW.artist_id IS NOT OLD.artist_id
  OR NEW.genres_json IS NOT OLD.genres_json
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_musicbrainz_artist_genres_delete AFTER DELETE ON musicbrainz_artist_genres
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER insight_musicbrainz_artist_genres_insert AFTER INSERT ON musicbrainz_artist_genres
BEGIN
    UPDATE insight_catalog_version SET version = version + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER insight_musicbrainz_artist_genres_insert;

DROP TRIGGER insight_musicbrainz_artist_genres_delete;

DROP TRIGGER insight_musicbrainz_artist_genres_update;

DROP TRIGGER insight_album_artists_insert;

DROP TRIGGER insight_album_artists_delete;

DROP TRIGGER insight_album_artists_update;

DROP TRIGGER insight_track_artists_insert;

DROP TRIGGER insight_track_artists_delete;

DROP TRIGGER insight_track_artists_update;

DROP TRIGGER insight_artists_delete;

DROP TRIGGER insight_artists_update;

DROP TRIGGER insight_albums_delete;

DROP TRIGGER insight_albums_update;

DROP TRIGGER insight_tracks_delete;

DROP TRIGGER insight_tracks_update;

DROP TRIGGER insight_listen_artists_update;

DROP TRIGGER insight_listen_artists_delete;

DROP TRIGGER insight_listen_artists_insert;

DROP TRIGGER insight_listens_update;

DROP TRIGGER insight_listens_delete;

DROP TRIGGER insight_listens_insert;

DROP TABLE insight_catalog_version;

DROP TABLE insight_history_versions;
