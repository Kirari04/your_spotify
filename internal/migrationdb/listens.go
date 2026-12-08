package migrationdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type listenDetails struct {
	UnresolvedAlbum   string               `json:",omitempty"`
	UnresolvedArtist  string               `json:",omitempty"`
	MissingCredits    map[int64]string     `json:",omitempty"`
	VisibilityReasons []string             `json:",omitempty"`
	UnprojectedAtMS   *int64               `json:",omitempty"`
	Unprojected       *mongomigrate.Listen `json:",omitempty"`
}

func writeListen(ctx context.Context, tx *storage.Tx, row *mongomigrate.Listen, existing sql.NullInt64) (projection, error) {
	var p projection
	owner, err := getMapping(ctx, tx.Queries, mongomigrate.Users, row.OwnerID)
	if err != nil {
		return p, err
	}
	track, err := tx.GetTrackBySpotifyID(ctx, row.TrackID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	if !owner.DestinationID.Valid {
		p.issue("unresolved-playback-owner")
	}
	if track.ID == 0 {
		p.issue("unresolved-playback-track")
	}
	playedAt := millis(row.PlayedAt)
	validTime := playedAt.Valid && playedAt.Int64 >= -62135596800000 && playedAt.Int64 <= 253402300799999
	if !owner.DestinationID.Valid || track.ID == 0 || !validTime || !validDuration(row.DurationMS) {
		retained := *row
		retained.PlayedAt = nil
		details := listenDetails{Unprojected: &retained}
		if playedAt.Valid {
			details.UnprojectedAtMS = &playedAt.Int64
		}
		p.details = details
		p.issue("unprojected-listen")
		return p, nil
	}

	album, err := albumRef(ctx, tx.Queries, row.AlbumID)
	if err != nil {
		return p, err
	}
	artist, err := artistRef(ctx, tx.Queries, row.PrimaryArtistID)
	if err != nil {
		return p, err
	}
	details := listenDetails{VisibilityReasons: row.VisibilityReasons}
	if row.AlbumID != "" && !album.Valid {
		details.UnresolvedAlbum = row.AlbumID
		p.issue("unresolved-playback-album")
	}
	if row.PrimaryArtistID != "" && !artist.Valid {
		details.UnresolvedArtist = row.PrimaryArtistID
		p.issue("unresolved-playback-primary-artist")
	}
	canonicalID, _, err := canonical(ctx, tx.Queries, track)
	if err != nil {
		return p, err
	}
	id, err := tx.UpsertMongoListen(ctx, storedb.UpsertMongoListenParams{
		ID: existing, UserID: owner.DestinationID.Int64, TrackID: canonicalID, OriginalTrackID: track.ID,
		AlbumID: album, PrimaryArtistID: artist, PlayedAtMS: playedAt.Int64, DurationMS: *row.DurationMS,
		Removed: row.Removed, ArtistBlacklisted: row.ArtistBlacklisted,
		LegacyHidden: hasLegacyVisibility(row),
	})
	if err != nil {
		return p, err
	}
	p.id = key(id)
	if existing.Valid {
		if err := tx.ClearMongoListenArtists(ctx, id); err != nil {
			return p, err
		}
	}
	for position, sourceID := range row.ArtistIDs {
		credit, err := artistRef(ctx, tx.Queries, sourceID)
		if err != nil {
			return p, err
		}
		if credit.Valid {
			if err := tx.AddListenArtist(ctx, storedb.AddListenArtistParams{ListenID: id, Position: int64(position), ArtistID: credit.Int64}); err != nil {
				return p, err
			}
			continue
		}
		if details.MissingCredits == nil {
			details.MissingCredits = make(map[int64]string)
			p.issue("unresolved-playback-artist-credit")
		}
		details.MissingCredits[int64(position)] = sourceID
	}
	p.details = details
	return p, nil
}

func hasLegacyVisibility(row *mongomigrate.Listen) bool {
	if !row.OverallHidden {
		return false
	}
	return (!row.Removed && !row.ArtistBlacklisted) || slices.ContainsFunc(row.VisibilityReasons, func(reason string) bool {
		return reason != "artist" && reason != "listen"
	})
}

func readListen(ctx context.Context, q *storedb.Queries, mapping storedb.MongoSourceRecord) (*mongomigrate.Listen, error) {
	details, err := decodeDetails[listenDetails](mapping)
	if err != nil {
		return nil, err
	}
	id := mongomigrate.SourceID(mapping.SourceID)
	if !mapping.DestinationID.Valid {
		if details.Unprojected == nil || details.Unprojected.SourceID != id {
			return nil, errors.New("unprojected listen is missing its original facts")
		}
		if details.UnprojectedAtMS != nil {
			playedAt := time.UnixMilli(*details.UnprojectedAtMS).UTC()
			details.Unprojected.PlayedAt = &playedAt
		}
		return details.Unprojected, nil
	}
	row, err := q.GetMongoListen(ctx, mapping.DestinationID.Int64)
	if err != nil {
		return nil, err
	}
	canonicalID := row.OriginalTrackID
	if row.CanonicalTrackID.Valid {
		canonicalID = row.CanonicalTrackID.Int64
	}
	if row.TrackID != canonicalID {
		return nil, errors.New("listen has the wrong canonical track")
	}
	credits, err := q.GetMongoListenArtists(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(credits)+len(details.MissingCredits))
	positions := make([]bool, len(ids))
	claim := func(position int64, spotifyID string) error {
		if position < 0 || position >= int64(len(ids)) || positions[position] {
			return fmt.Errorf("invalid credit position %d", position)
		}
		ids[position], positions[position] = spotifyID, true
		return nil
	}
	for _, credit := range credits {
		if err := claim(credit.Position, credit.SpotifyID); err != nil {
			return nil, err
		}
	}
	for position, spotifyID := range details.MissingCredits {
		if err := claim(position, spotifyID); err != nil {
			return nil, err
		}
	}
	album, artist := row.AlbumSpotifyID, row.PrimarySpotifyID
	if !row.AlbumID.Valid {
		album = details.UnresolvedAlbum
	}
	if !row.PrimaryArtistID.Valid {
		artist = details.UnresolvedArtist
	}
	playedAt, duration := time.UnixMilli(row.PlayedAtMS).UTC(), row.DurationMS
	return &mongomigrate.Listen{
		Identity: mongomigrate.Identity{SourceID: id}, OwnerID: mongomigrate.SourceID(row.OwnerSourceID),
		TrackID: row.OriginalSpotifyID, AlbumID: album, PrimaryArtistID: artist, ArtistIDs: ids,
		DurationMS: &duration, PlayedAt: &playedAt, ArtistBlacklisted: row.ArtistBlacklisted, Removed: row.Removed,
		OverallHidden: row.LegacyHidden || row.Removed || row.ArtistBlacklisted, VisibilityReasons: details.VisibilityReasons,
	}, nil
}
