-- +goose Up

CREATE VIRTUAL TABLE tracks_name_search USING fts5(
    name, content = 'tracks', content_rowid = 'id', tokenize = 'trigram'
);
INSERT INTO tracks_name_search (tracks_name_search) VALUES ('rebuild');

-- +goose StatementBegin
CREATE TRIGGER tracks_name_search_insert AFTER INSERT ON tracks BEGIN
    INSERT INTO tracks_name_search (rowid, name) VALUES (NEW.id, NEW.name);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER tracks_name_search_update AFTER UPDATE OF name ON tracks
WHEN OLD.name IS NOT NEW.name BEGIN
    INSERT INTO tracks_name_search (tracks_name_search, rowid, name) VALUES ('delete', OLD.id, OLD.name);
    INSERT INTO tracks_name_search (rowid, name) VALUES (NEW.id, NEW.name);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER tracks_name_search_delete AFTER DELETE ON tracks BEGIN
    INSERT INTO tracks_name_search (tracks_name_search, rowid, name) VALUES ('delete', OLD.id, OLD.name);
END;
-- +goose StatementEnd

CREATE VIRTUAL TABLE albums_name_search USING fts5(
    name, content = 'albums', content_rowid = 'id', tokenize = 'trigram'
);
INSERT INTO albums_name_search (albums_name_search) VALUES ('rebuild');

-- +goose StatementBegin
CREATE TRIGGER albums_name_search_insert AFTER INSERT ON albums BEGIN
    INSERT INTO albums_name_search (rowid, name) VALUES (NEW.id, NEW.name);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER albums_name_search_update AFTER UPDATE OF name ON albums
WHEN OLD.name IS NOT NEW.name BEGIN
    INSERT INTO albums_name_search (albums_name_search, rowid, name) VALUES ('delete', OLD.id, OLD.name);
    INSERT INTO albums_name_search (rowid, name) VALUES (NEW.id, NEW.name);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER albums_name_search_delete AFTER DELETE ON albums BEGIN
    INSERT INTO albums_name_search (albums_name_search, rowid, name) VALUES ('delete', OLD.id, OLD.name);
END;
-- +goose StatementEnd

CREATE VIRTUAL TABLE artists_name_search USING fts5(
    name, content = 'artists', content_rowid = 'id', tokenize = 'trigram'
);
INSERT INTO artists_name_search (artists_name_search) VALUES ('rebuild');

-- +goose StatementBegin
CREATE TRIGGER artists_name_search_insert AFTER INSERT ON artists BEGIN
    INSERT INTO artists_name_search (rowid, name) VALUES (NEW.id, NEW.name);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER artists_name_search_update AFTER UPDATE OF name ON artists
WHEN OLD.name IS NOT NEW.name BEGIN
    INSERT INTO artists_name_search (artists_name_search, rowid, name) VALUES ('delete', OLD.id, OLD.name);
    INSERT INTO artists_name_search (rowid, name) VALUES (NEW.id, NEW.name);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER artists_name_search_delete AFTER DELETE ON artists BEGIN
    INSERT INTO artists_name_search (artists_name_search, rowid, name) VALUES ('delete', OLD.id, OLD.name);
END;
-- +goose StatementEnd

CREATE INDEX listens_visible_by_track ON listens (user_id, track_id)
    WHERE removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE;
CREATE INDEX listens_visible_by_album ON listens (user_id, album_id)
    WHERE removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE AND album_id IS NOT NULL;
CREATE INDEX listen_artists_by_artist ON listen_artists (artist_id, listen_id);

-- +goose Down
DROP INDEX listen_artists_by_artist;
DROP INDEX listens_visible_by_album;
DROP INDEX listens_visible_by_track;

DROP TRIGGER artists_name_search_delete;
DROP TRIGGER artists_name_search_update;
DROP TRIGGER artists_name_search_insert;
DROP TABLE artists_name_search;

DROP TRIGGER albums_name_search_delete;
DROP TRIGGER albums_name_search_update;
DROP TRIGGER albums_name_search_insert;
DROP TABLE albums_name_search;

DROP TRIGGER tracks_name_search_delete;
DROP TRIGGER tracks_name_search_update;
DROP TRIGGER tracks_name_search_insert;
DROP TABLE tracks_name_search;
