-- +goose Up
CREATE INDEX tracks_album_detail ON tracks (album_id);
CREATE INDEX listens_album_detail_history ON listens (user_id, album_id, played_at_ms)
    WHERE removed = FALSE AND album_id IS NOT NULL;

-- Keep the playback scope alongside each ordered credit so a detail query can
-- seek straight to an artist's credits for one account and time range.
ALTER TABLE listen_artists ADD COLUMN user_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE listen_artists ADD COLUMN played_at_ms INTEGER NOT NULL DEFAULT 0;

UPDATE listen_artists
SET (user_id, played_at_ms) = (SELECT user_id, played_at_ms FROM listens WHERE id = listen_id);

CREATE INDEX listen_artists_detail_history ON listen_artists (user_id, artist_id, played_at_ms, listen_id);

-- +goose StatementBegin
CREATE TRIGGER listen_artists_detail_insert AFTER INSERT ON listen_artists
BEGIN
    UPDATE listen_artists
    SET (user_id, played_at_ms) = (SELECT user_id, played_at_ms FROM listens WHERE id = NEW.listen_id)
    WHERE listen_id = NEW.listen_id AND position = NEW.position;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER listen_artists_detail_move AFTER UPDATE OF listen_id ON listen_artists
BEGIN
    UPDATE listen_artists
    SET (user_id, played_at_ms) = (SELECT user_id, played_at_ms FROM listens WHERE id = NEW.listen_id)
    WHERE listen_id = NEW.listen_id AND position = NEW.position;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER listens_detail_scope_update AFTER UPDATE OF user_id, played_at_ms ON listens
WHEN NEW.user_id <> OLD.user_id OR NEW.played_at_ms <> OLD.played_at_ms
BEGIN
    UPDATE listen_artists SET user_id = NEW.user_id, played_at_ms = NEW.played_at_ms WHERE listen_id = NEW.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER listens_detail_scope_update;
DROP TRIGGER listen_artists_detail_move;
DROP TRIGGER listen_artists_detail_insert;
DROP INDEX listen_artists_detail_history;
ALTER TABLE listen_artists DROP COLUMN played_at_ms;
ALTER TABLE listen_artists DROP COLUMN user_id;
DROP INDEX listens_album_detail_history;
DROP INDEX tracks_album_detail;
