package storage

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func (tx *Tx) CreateUser(ctx context.Context, input storedb.CreateUserParams) (storedb.User, error) {
	user, err := tx.Queries.CreateUser(ctx, input)
	if err != nil {
		return storedb.User{}, err
	}
	return user, tx.CreateDefaultUserSettings(ctx, user.ID)
}

func (tx *Tx) UpsertArtist(ctx context.Context, input storedb.UpsertArtistParams) (storedb.Artist, error) {
	input.MetadataJSON = defaultMetadata(input.MetadataJSON)
	return tx.Queries.UpsertArtist(ctx, input)
}

func (tx *Tx) UpsertAlbum(ctx context.Context, input storedb.UpsertAlbumParams) (storedb.Album, error) {
	input.MetadataJSON = defaultMetadata(input.MetadataJSON)
	return tx.Queries.UpsertAlbum(ctx, input)
}

// UpsertTrack refreshes the full catalog row. Supply the current name, album,
// duration and metadata, since empty values replace existing values. A missing
// ISRC retains the existing ISRC.
func (tx *Tx) UpsertTrack(ctx context.Context, input storedb.UpsertTrackParams) (storedb.Track, error) {
	input.MetadataJSON = defaultMetadata(input.MetadataJSON)
	if input.ISRC.Valid {
		input.ISRC.String = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(input.ISRC.String), "-", ""))
		input.ISRC.Valid = input.ISRC.String != ""
	}
	return tx.Queries.UpsertTrack(ctx, input)
}

func defaultMetadata(metadata string) string {
	if metadata == "" {
		return "{}"
	}
	return metadata
}

func (tx *Tx) ReplaceAlbumArtists(ctx context.Context, albumID int64, artistIDs []int64) error {
	for position, artistID := range artistIDs {
		err := tx.PutAlbumArtist(ctx, storedb.PutAlbumArtistParams{
			AlbumID: albumID, Position: int64(position), ArtistID: artistID,
		})
		if err != nil {
			return err
		}
	}
	return tx.TrimAlbumArtists(ctx, storedb.TrimAlbumArtistsParams{AlbumID: albumID, Positions: int64(len(artistIDs))})
}

func (tx *Tx) ReplaceTrackArtists(ctx context.Context, trackID int64, artistIDs []int64) error {
	for position, artistID := range artistIDs {
		err := tx.PutTrackArtist(ctx, storedb.PutTrackArtistParams{
			TrackID: trackID, Position: int64(position), ArtistID: artistID,
		})
		if err != nil {
			return err
		}
	}
	return tx.TrimTrackArtists(ctx, storedb.TrimTrackArtistsParams{TrackID: trackID, Positions: int64(len(artistIDs))})
}

func canonicalTrackID(ctx context.Context, queries *storedb.Queries, trackID int64) (int64, error) {
	track, err := queries.GetTrack(ctx, trackID)
	if err != nil {
		return 0, err
	}
	if track.MergedInto.Valid {
		return track.MergedInto.Int64, nil
	}
	return track.ID, nil
}

func (s *Store) CanonicalTrackID(ctx context.Context, trackID int64) (int64, error) {
	return canonicalTrackID(ctx, s.Read(), trackID)
}

// MergeTracks collapses the losing track's family into the winning track's family.
// Each alias points directly at the canonical track, including aliases inherited
// through earlier merges. Playback album, credits, duration and visibility stay on
// each listen.
func (tx *Tx) MergeTracks(ctx context.Context, losingID, winningID int64) error {
	previousID, err := canonicalTrackID(ctx, tx.Queries, losingID)
	if err != nil {
		return err
	}
	canonicalID, err := canonicalTrackID(ctx, tx.Queries, winningID)
	if err != nil {
		return err
	}
	if previousID == canonicalID {
		return nil
	}
	if err := tx.LinkTrackFamily(ctx, storedb.LinkTrackFamilyParams{
		CanonicalID: sql.NullInt64{Int64: canonicalID, Valid: true},
		PreviousID:  previousID,
	}); err != nil {
		return err
	}
	return tx.MoveCanonicalListens(ctx, storedb.MoveCanonicalListensParams{
		CanonicalID: canonicalID, PreviousID: previousID,
	})
}
