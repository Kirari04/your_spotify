-- +goose Up
CREATE INDEX listens_by_primary_artist ON listens (user_id, primary_artist_id)
    WHERE primary_artist_id IS NOT NULL;

-- +goose Down
DROP INDEX listens_by_primary_artist;
