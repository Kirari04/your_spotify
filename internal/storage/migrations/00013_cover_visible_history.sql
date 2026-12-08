-- +goose Up
DROP INDEX listens_visible_history;
CREATE INDEX listens_visible_history ON listens
    (user_id, played_at_ms DESC, id DESC, track_id, album_id, primary_artist_id, duration_ms)
    WHERE removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE;

-- +goose Down
DROP INDEX listens_visible_history;
CREATE INDEX listens_visible_history ON listens (user_id, played_at_ms DESC, id DESC)
    WHERE removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE;
