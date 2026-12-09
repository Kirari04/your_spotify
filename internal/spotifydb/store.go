// Package spotifydb implements the Spotify client's persistence contracts in SQLite.
package spotifydb

import (
	"database/sql"
	"time"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
)

type Store struct {
	db *storage.Store
}

func New(db *storage.Store) *Store {
	return &Store{db: db}
}

var (
	_ spotify.RequestStore     = (*Store)(nil)
	_ spotify.CredentialsStore = (*Store)(nil)
	_ spotify.PollStore        = (*Store)(nil)
	_ spotify.ProfileStore     = (*Store)(nil)
)

func optionalText(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func optionalTime(value time.Time) sql.NullInt64 {
	if value.IsZero() {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: value.UnixMilli(), Valid: true}
}
