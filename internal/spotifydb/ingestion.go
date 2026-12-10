package spotifydb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func (s *Store) ListPollAccounts(ctx context.Context) ([]spotify.PollAccount, error) {
	users, err := s.db.Read().ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]spotify.PollAccount, 0, len(users))
	for _, user := range users {
		// An unflagged account can still have a usable refresh token when its
		// access token is empty. The client handles an absent or expired grant.
		if !user.SpotifyReauthRequired {
			account := spotify.PollAccount{UserID: user.SpotifyID, ImageURL: user.SpotifyImageURL}
			if user.SpotifyProfileCheckedAtMS.Valid {
				account.ProfileCheckedAt = time.UnixMilli(user.SpotifyProfileCheckedAtMS.Int64).UTC()
			}
			accounts = append(accounts, account)
		}
	}
	return accounts, nil
}

func (s *Store) SaveProfileImage(ctx context.Context, userID, imageURL string, checkedAt time.Time) error {
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		return tx.SetSpotifyProfile(ctx, storedb.SetSpotifyProfileParams{
			SpotifyID: userID, ImageURL: imageURL, CheckedAtMS: optionalTime(checkedAt),
		})
	})
}

func (s *Store) WithIngestion(ctx context.Context, fn func(spotify.IngestionTx) error) error {
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		return fn(ingestionTx{tx: tx})
	})
}

type ingestionTx struct {
	tx *storage.Tx
}

func (i ingestionTx) RecordTrackingCheck(ctx context.Context, userID string, startedAt, checkedAt time.Time) error {
	user, err := i.tx.GetUserBySpotifyID(ctx, userID)
	if err != nil || user.SpotifyReauthRequired {
		return err
	}
	return recordTrackingCheck(ctx, i.tx, user.ID, startedAt, checkedAt)
}

func (i ingestionTx) HasListen(ctx context.Context, userID string, trackIDs []string, after, before time.Time) (bool, error) {
	first := after.UnixMilli() + 1
	last := firstMillisecondAtOrAfter(before) - 1
	if first > last || len(trackIDs) == 0 {
		return false, nil
	}
	user, err := i.tx.GetUserBySpotifyID(ctx, userID)
	if err != nil {
		return false, err
	}
	checked := make(map[int64]bool)
	for _, spotifyID := range trackIDs {
		track, err := i.tx.GetTrackBySpotifyID(ctx, spotifyID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return false, err
		}
		for _, id := range []int64{track.ID, track.MergedInto.Int64} {
			if id == 0 || checked[id] {
				continue
			}
			checked[id] = true
			_, err := i.tx.FindDuplicateListen(ctx, storedb.FindDuplicateListenParams{
				UserID: user.ID, TrackID: id, FirstMS: first, LastMS: last,
			})
			if !errors.Is(err, sql.ErrNoRows) {
				return err == nil, err
			}
		}
	}
	return false, nil
}

func (i ingestionTx) InsertListen(ctx context.Context, listen spotify.Listen) error {
	if listen.DurationMS < 0 || uint64(listen.DurationMS) > math.MaxUint32 {
		return fmt.Errorf("invalid Spotify playback duration: %d", listen.DurationMS)
	}
	user, err := i.tx.GetUserBySpotifyID(ctx, listen.UserID)
	if err != nil {
		return err
	}
	originalID := listen.OriginalTrackID
	if originalID == "" {
		originalID = listen.TrackID
	}
	track, err := i.tx.GetTrackBySpotifyID(ctx, originalID)
	if err != nil {
		return err
	}
	album, err := i.tx.GetAlbumBySpotifyID(ctx, listen.AlbumID)
	if err != nil {
		return err
	}
	primary, err := i.tx.GetArtistBySpotifyID(ctx, listen.PrimaryArtistID)
	if err != nil {
		return err
	}
	artistIDs := make([]int64, 0, len(listen.ArtistIDs))
	for _, spotifyID := range listen.ArtistIDs {
		artist, err := i.tx.GetArtistBySpotifyID(ctx, spotifyID)
		if err != nil {
			return err
		}
		artistIDs = append(artistIDs, artist.ID)
	}

	// The poller checks the whole page before any inserts so genuine short
	// repeats on the same page remain separate listens.
	_, err = i.tx.InsertListen(ctx, storage.ListenInput{
		UserID: user.ID, OriginalTrackID: track.ID, AlbumID: catalogID(album.ID), PrimaryArtistID: catalogID(primary.ID),
		ArtistIDs: artistIDs, PlayedAt: listen.PlayedAt, DurationMS: uint32(listen.DurationMS),
	})
	if err != nil {
		return err
	}
	return i.tx.SetEarlierFirstListen(ctx, storedb.SetEarlierFirstListenParams{
		UserID: user.ID, PlayedAtMS: catalogID(listen.PlayedAt.UnixMilli()),
	})
}

func catalogID(id int64) sql.NullInt64 {
	return sql.NullInt64{Int64: id, Valid: true}
}
