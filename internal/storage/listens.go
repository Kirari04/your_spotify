package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type ListenInput struct {
	UserID          int64
	OriginalTrackID int64
	AlbumID         sql.NullInt64
	PrimaryArtistID sql.NullInt64
	ArtistIDs       []int64
	PlayedAt        time.Time
	DurationMS      uint32
	Removed         bool
	// An explicit flag preserves source data when migrating. Otherwise playback's
	// primary artist is checked against the owner's current blacklist.
	ArtistBlacklisted *bool
}

// InsertListen stores a source row as-is, including repeated plays at the same time.
// Ingestion that should skip duplicates uses InsertListenIfNew.
func (tx *Tx) InsertListen(ctx context.Context, input ListenInput) (int64, error) {
	if !validPlayTime(input.PlayedAt) {
		return 0, errors.New("played at must be in UTC years 1 through 9999")
	}
	canonicalID, err := canonicalTrackID(ctx, tx.Queries, input.OriginalTrackID)
	if err != nil {
		return 0, err
	}
	return tx.insertListen(ctx, input, canonicalID)
}

// InsertListenIfNew atomically checks for a duplicate and inserts the play. A
// zero window matches the exact stored millisecond. A positive window matches
// plays strictly inside it. The returned ID is the matched or inserted listen.
func (tx *Tx) InsertListenIfNew(ctx context.Context, input ListenInput, window time.Duration) (id int64, inserted bool, err error) {
	if !validPlayTime(input.PlayedAt) {
		return 0, false, errors.New("played at must be in UTC years 1 through 9999")
	}
	if window < 0 {
		return 0, false, errors.New("duplicate window must be nonnegative")
	}
	canonicalID, err := canonicalTrackID(ctx, tx.Queries, input.OriginalTrackID)
	if err != nil {
		return 0, false, err
	}
	first, last := input.PlayedAt.UnixMilli(), input.PlayedAt.UnixMilli()
	if window > 0 {
		first = input.PlayedAt.Add(-window).UnixMilli() + 1
		last = lastMillisecondBefore(input.PlayedAt.Add(window))
	}

	id, err = tx.FindDuplicateListen(ctx, storedb.FindDuplicateListenParams{
		UserID: input.UserID, TrackID: canonicalID, FirstMS: first, LastMS: last,
	})
	if err == nil {
		return id, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	id, err = tx.insertListen(ctx, input, canonicalID)
	return id, err == nil, err
}

func (tx *Tx) insertListen(ctx context.Context, input ListenInput, trackID int64) (int64, error) {
	blacklisted := false
	if input.ArtistBlacklisted != nil {
		blacklisted = *input.ArtistBlacklisted
	} else if input.PrimaryArtistID.Valid {
		count, err := tx.CountBlacklistedArtist(ctx, storedb.CountBlacklistedArtistParams{
			UserID: input.UserID, ArtistID: input.PrimaryArtistID.Int64,
		})
		if err != nil {
			return 0, err
		}
		blacklisted = count > 0
	}

	id, err := tx.Queries.InsertListen(ctx, storedb.InsertListenParams{
		UserID: input.UserID, TrackID: trackID, OriginalTrackID: input.OriginalTrackID,
		AlbumID: input.AlbumID, PrimaryArtistID: input.PrimaryArtistID,
		PlayedAtMS: input.PlayedAt.UnixMilli(), DurationMS: int64(input.DurationMS),
		Removed: input.Removed, ArtistBlacklisted: blacklisted,
	})
	if err != nil {
		return 0, err
	}
	for position, artistID := range input.ArtistIDs {
		if err := tx.AddListenArtist(ctx, storedb.AddListenArtistParams{
			ListenID: id, Position: int64(position), ArtistID: artistID,
		}); err != nil {
			return 0, fmt.Errorf("store listen artist: %w", err)
		}
	}
	return id, nil
}

// SetArtistBlacklisted updates the owner's settings and the listens whose original
// primary artist matches. Independently removed listens retain that flag.
func (tx *Tx) SetArtistBlacklisted(ctx context.Context, userID, artistID int64, blacklisted bool) error {
	if blacklisted {
		if err := tx.AddBlacklistedArtist(ctx, storedb.AddBlacklistedArtistParams{UserID: userID, ArtistID: artistID}); err != nil {
			return err
		}
	} else {
		if err := tx.DeleteBlacklistedArtist(ctx, storedb.DeleteBlacklistedArtistParams{UserID: userID, ArtistID: artistID}); err != nil {
			return err
		}
	}
	return tx.SetListensByPrimaryArtistBlacklisted(ctx, storedb.SetListensByPrimaryArtistBlacklistedParams{
		ArtistBlacklisted: blacklisted,
		UserID:            userID,
		PrimaryArtistID:   sql.NullInt64{Int64: artistID, Valid: true},
	})
}

// SetListensRemoved changes the removal flag only on rows belonging to userID.
// It returns the number of rows changed. Repeating an update is harmless.
func (s *Store) SetListensRemoved(ctx context.Context, userID int64, ids []int64, removed bool) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var total int64
	err := s.Write(ctx, func(tx *Tx) error {
		// Keep each statement comfortably below SQLite's parameter limit.
		for batch := range slices.Chunk(ids, 500) {
			count, err := tx.SetOwnedListensRemoved(ctx, storedb.SetOwnedListensRemovedParams{
				Removed: removed, UserID: userID, ListenIds: batch,
			})
			if err != nil {
				return err
			}
			total += count
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return total, nil
}

func validPlayTime(at time.Time) bool {
	year := at.UTC().Year()
	return 1 <= year && year <= 9999
}
