-- +goose Up
-- Order an account's plays of a recorded primary artist by time, so artist
-- details can seek the plays whose credits leave out that artist within a
-- period and page through them in playback order.
DROP INDEX listens_by_primary_artist;
CREATE INDEX listens_by_primary_artist ON listens (user_id, primary_artist_id, played_at_ms)
    WHERE primary_artist_id IS NOT NULL;

-- +goose Down
DROP INDEX listens_by_primary_artist;
CREATE INDEX listens_by_primary_artist ON listens (user_id, primary_artist_id)
    WHERE primary_artist_id IS NOT NULL;
