package application

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/Kirari04/your_spotify/internal/httpserver"
	"github.com/Kirari04/your_spotify/internal/oauthflow"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type repository struct {
	db       *storage.Store
	timezone string
}

func (r repository) SessionUser(ctx context.Context, id int64) (httpserver.User, error) {
	user, err := r.db.Read().GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return httpserver.User{}, httpserver.ErrUserNotFound
	}
	if err != nil {
		return httpserver.User{}, err
	}
	settings, err := r.db.Read().GetUserSettings(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return httpserver.User{}, err
	}
	timezone := r.timezone
	if settings.Timezone.Valid && settings.Timezone.String != "" {
		timezone = settings.Timezone.String
	}
	dateFormat := settings.DateFormat
	weekStartsOn := uint32(settings.WeekStartsOn)
	if errors.Is(err, sql.ErrNoRows) {
		dateFormat = "default"
		weekStartsOn = 1
	}
	block, err := r.db.Read().GetSpotifyBlock(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return httpserver.User{}, err
	}
	var blockedUntil time.Time
	if block.UntilMS > time.Now().UnixMilli() {
		blockedUntil = time.UnixMilli(block.UntilMS).UTC()
	}
	authorization, err := r.db.Read().GetSpotifyAuthorizedAt(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return httpserver.User{}, err
	}
	var authorizedAt time.Time
	if authorization.Valid {
		authorizedAt = time.UnixMilli(authorization.Int64).UTC()
	}
	return httpserver.User{
		ID: user.ID, DisplayName: user.DisplayName, Admin: user.Admin, Timezone: timezone,
		SpotifyReauthRequired: user.SpotifyReauthRequired, DateFormat: dateFormat,
		WeekStartsOn: weekStartsOn, SpotifyBlockedUntil: blockedUntil, SpotifyAuthorizedAt: authorizedAt,
		ImageURL: spotify.CurrentImageURL(user.SpotifyImageURL, time.Now()),
	}, nil
}

func (r repository) History(ctx context.Context, req httpserver.HistoryQuery) (httpserver.HistoryPage, error) {
	query := storage.HistoryQuery{
		UserID: req.UserID, PageSize: req.Limit, Start: req.Start, End: req.End, RemovedOnly: req.RemovedOnly,
	}
	if req.Before != nil {
		query.Before = &storage.HistoryCursor{PlayedAt: req.Before.PlayedAt.Truncate(time.Millisecond), ID: req.Before.ListenID}
	}
	result, err := r.db.ListHistory(ctx, query)
	if err != nil {
		return httpserver.HistoryPage{}, err
	}
	page := httpserver.HistoryPage{Listens: make([]httpserver.Listen, 0, len(result.Listens))}
	if result.Next != nil {
		page.Next = &httpserver.HistoryPosition{PlayedAt: result.Next.PlayedAt, ListenID: result.Next.ID}
	}
	for _, listen := range result.Listens {
		entry := httpserver.Listen{
			ID: listen.ID, TrackID: listen.TrackSpotifyID, TrackName: listen.TrackName,
			AlbumID: listen.AlbumSpotifyID, AlbumName: listen.AlbumName, CoverURL: listen.CoverURL,
			PlayedAt: listen.PlayedAt, DurationMS: listen.DurationMS, Removed: listen.Removed,
		}
		for _, artist := range listen.Artists {
			entry.Artists = append(entry.Artists, httpserver.Artist{ID: artist.SpotifyID, Name: artist.Name})
		}
		page.Listens = append(page.Listens, entry)
	}
	return page, nil
}

func (r repository) SetListensRemoved(ctx context.Context, userID int64, ids []int64, removed bool) error {
	_, err := r.db.SetListensRemoved(ctx, userID, ids, removed)
	return err
}

func (r repository) InsertSession(ctx context.Context, digest [32]byte, userID int64, expires time.Time) error {
	return r.db.Write(ctx, func(tx *storage.Tx) error {
		if _, err := tx.DeleteExpiredSessions(ctx, time.Now().UnixMilli()); err != nil {
			return err
		}
		return tx.CreateSession(ctx, storedb.CreateSessionParams{
			TokenHash: digest[:], UserID: userID, ExpiresAtMS: expires.UnixMilli(),
		})
	})
}

func (r repository) SessionUserID(ctx context.Context, digest [32]byte, now time.Time) (int64, error) {
	user, err := r.db.Read().GetSessionUser(ctx, storedb.GetSessionUserParams{TokenHash: digest[:], NowMS: now.UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return user.ID, err
}

func (r repository) DeleteSession(ctx context.Context, digest [32]byte) error {
	return r.db.Write(ctx, func(tx *storage.Tx) error { return tx.DeleteSession(ctx, digest[:]) })
}

func (r repository) SaveSpotifyLogin(ctx context.Context, account oauthflow.Account) (int64, error) {
	var id int64
	err := r.db.Write(ctx, func(tx *storage.Tx) error {
		user, err := tx.GetUserBySpotifyID(ctx, account.SpotifyID)
		if errors.Is(err, sql.ErrNoRows) {
			user, err = createAccount(ctx, tx, account)
		}
		if err != nil {
			return err
		}
		id = user.ID
		credentials := storedb.PutSpotifyCredentialsParams{
			UserID: id, TokenType: "Bearer", AccessToken: sql.NullString{String: account.AccessToken, Valid: true},
			RefreshToken: sql.NullString{String: account.RefreshToken, Valid: account.RefreshToken != ""},
			ExpiresAtMS:  sql.NullInt64{Int64: account.ExpiresAt.UnixMilli(), Valid: !account.ExpiresAt.IsZero()},
		}
		if credentials.RefreshToken.Valid {
			credentials.AuthorizedAtMS = sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true}
		} else {
			previous, err := tx.GetSpotifyCredentials(ctx, id)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			credentials.RefreshToken = previous.RefreshToken
			credentials.AuthorizedAtMS = previous.AuthorizedAtMS
		}
		if _, err := tx.PutSpotifyCredentials(ctx, credentials); err != nil {
			return err
		}
		if err := tx.SetSpotifyProfile(ctx, storedb.SetSpotifyProfileParams{
			SpotifyID: account.SpotifyID, ImageURL: account.ImageURL,
			CheckedAtMS: sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true},
		}); err != nil {
			return err
		}
		return tx.SetSpotifyReauthRequired(ctx, storedb.SetSpotifyReauthRequiredParams{ID: id})
	})
	return id, err
}

func createAccount(ctx context.Context, tx *storage.Tx, account oauthflow.Account) (storedb.User, error) {
	settings, err := tx.GetInstanceSettings(ctx)
	if err != nil {
		return storedb.User{}, err
	}
	if !settings.AllowRegistrations {
		return storedb.User{}, oauthflow.ErrRegistrationsClosed
	}
	count, err := tx.CountUsers(ctx)
	if err != nil {
		return storedb.User{}, err
	}
	displayName := strings.TrimSpace(account.DisplayName)
	if displayName == "" {
		displayName = account.SpotifyID
	}
	user, err := tx.CreateUser(ctx, storedb.CreateUserParams{
		SpotifyID: account.SpotifyID, DisplayName: displayName, Admin: count == 0,
	})
	if err != nil {
		return storedb.User{}, err
	}
	// Only accounts created by a Spotify sign-up get the getting-started flow.
	return user, tx.StartAccountOnboarding(ctx, user.ID)
}
