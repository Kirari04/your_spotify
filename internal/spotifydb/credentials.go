package spotifydb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func (s *Store) LoadCredentials(ctx context.Context, userID string) (spotify.Credentials, error) {
	row, err := s.db.Read().GetSpotifyAccountCredentials(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return spotify.Credentials{}, spotify.ErrReauthRequired
	}
	if err != nil {
		return spotify.Credentials{}, err
	}
	credentials := spotify.Credentials{
		AccessToken:    row.AccessToken.String,
		RefreshToken:   row.RefreshToken.String,
		ReauthRequired: row.SpotifyReauthRequired,
		Revision:       row.Revision,
	}
	if row.ExpiresAtMS.Valid {
		credentials.ExpiresAt = time.UnixMilli(row.ExpiresAtMS.Int64).UTC()
	}
	return credentials, nil
}

func (s *Store) CompareAndSwapCredentials(ctx context.Context, userID string, previous, next spotify.Credentials) (bool, error) {
	var saved bool
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := tx.GetSpotifyAccountCredentials(ctx, userID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if current.Revision != previous.Revision || current.SpotifyReauthRequired != previous.ReauthRequired {
			return nil
		}

		// Revocation clears the invalid grant while preserving its authorization
		// time. A missing grant also gets a revision when first written.
		switch {
		case next.ReauthRequired || current.Revision == 0:
			params := storedb.PutSpotifyCredentialsParams{
				UserID: current.UserID, TokenType: current.TokenType, AuthorizedAtMS: current.AuthorizedAtMS,
			}
			if !next.ReauthRequired {
				params.AccessToken = optionalText(next.AccessToken)
				params.RefreshToken = optionalText(next.RefreshToken)
				params.ExpiresAtMS = optionalTime(next.ExpiresAt)
			}
			_, err = tx.PutSpotifyCredentials(ctx, params)
		default:
			_, err = tx.RefreshSpotifyCredentials(ctx, storedb.RefreshSpotifyCredentialsParams{
				UserID: current.UserID, ExpectedRevision: current.Revision, TokenType: current.TokenType,
				AccessToken: optionalText(next.AccessToken), RefreshToken: optionalText(next.RefreshToken),
				ExpiresAtMS: optionalTime(next.ExpiresAt),
			})
		}
		if err != nil {
			return err
		}
		if current.SpotifyReauthRequired != next.ReauthRequired {
			err := tx.SetSpotifyReauthRequired(ctx, storedb.SetSpotifyReauthRequiredParams{
				ID: current.UserID, SpotifyReauthRequired: next.ReauthRequired,
			})
			if err != nil {
				return err
			}
			if next.ReauthRequired {
				if err := startAuthorizationInterruption(ctx, tx, current.UserID, time.Now()); err != nil {
					return err
				}
			}
		}
		saved = true
		return nil
	})
	return saved && err == nil, err
}
