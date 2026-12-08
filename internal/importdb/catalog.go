package importdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

// LookupCatalogTrack returns a locally reusable release with ordered credits.
// A nil result means Spotify lookup is needed for release metadata or ISRC.
func (s *Store) LookupCatalogTrack(ctx context.Context, id string) (result *historyimport.Track, err error) {
	err = s.db.Read().WithHistoryImportSnapshot(ctx, func(queries *storedb.Queries) error {
		track, err := queries.GetHistoryImportCatalogTrack(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if track.AlbumSpotifyID == "" || (track.ISRC.String == "" && track.CatalogChecked != 1) {
			return nil
		}
		artists, err := queries.ListTrackArtists(ctx, track.ID)
		if err != nil || len(artists) == 0 {
			return err
		}
		result = &historyimport.Track{
			ID: id, Name: track.Name, AlbumID: track.AlbumSpotifyID, DurationMS: track.DurationMS, ISRC: track.ISRC.String,
		}
		for _, artist := range artists {
			result.ArtistIDs = append(result.ArtistIDs, artist.SpotifyID)
		}
		return nil
	})
	return result, err
}

func storePlaybackCatalog(ctx context.Context, tx *storage.Tx, stored storedb.Track, isrc string, track historyimport.Track, staged *StagedCatalog) (storage.ListenInput, error) {
	var playback spotify.Track
	artists := make(map[string]spotify.Artist)
	if staged != nil {
		playback = staged.Track
		for _, artist := range playback.Artists {
			artists[artist.ID] = spotify.Artist{ArtistCredit: artist}
		}
		for _, artist := range playback.Album.Artists {
			if _, found := artists[artist.ID]; !found {
				artists[artist.ID] = spotify.Artist{ArtistCredit: artist}
			}
		}
		for _, artist := range staged.Artists {
			artists[artist.ID] = artist
		}
	}

	albumID := stored.AlbumID
	if track.AlbumID != "" || playback.Album.ID != "" {
		album := playback.Album
		if track.AlbumID != "" && track.AlbumID != album.ID {
			album = spotify.Album{ID: track.AlbumID}
		}
		id, err := storeAlbum(ctx, tx, album, artists)
		if err != nil {
			return storage.ListenInput{}, err
		}
		albumID = nullableID(id)
	}
	artistIDs := make([]int64, 0, len(track.ArtistIDs))
	for _, spotifyID := range track.ArtistIDs {
		if spotifyID == "" {
			continue
		}
		id, err := storeArtist(ctx, tx, spotifyID, artists[spotifyID])
		if err != nil {
			return storage.ListenInput{}, err
		}
		artistIDs = append(artistIDs, id)
	}
	metadata := stored.MetadataJSON
	if staged != nil && (metadata == "" || metadata == "{}") {
		data, err := json.Marshal(struct {
			DiscNumber  int  `json:"disc_number"`
			TrackNumber int  `json:"track_number"`
			Explicit    bool `json:"explicit"`
		}{playback.DiscNumber, playback.TrackNumber, playback.Explicit})
		if err != nil {
			return storage.ListenInput{}, err
		}
		metadata = string(data)
	}
	if staged != nil && staged.ISRCChecked && isrc == "" {
		var details map[string]json.RawMessage
		if json.Unmarshal([]byte(metadata), &details) == nil && details != nil {
			details["spotify_catalog_checked"] = json.RawMessage("true")
			data, err := json.Marshal(details)
			if err != nil {
				return storage.ListenInput{}, err
			}
			metadata = string(data)
		}
	}
	name := track.Name
	if name == "" {
		name = playback.Name
	}
	if name == "" {
		name = stored.Name
	}
	// The catalog retains an available name and metadata. The listen keeps
	// this response's release details even if an ISRC merge changes track_id.
	values := storedb.UpsertTrackParams{
		SpotifyID: track.ID, Name: name, AlbumID: albumID, DurationMS: track.DurationMS,
		ISRC: nullableText(isrc), MetadataJSON: metadata,
	}
	current := stored
	if stored.ID == 0 || stored.Name != values.Name || stored.AlbumID != values.AlbumID ||
		stored.DurationMS != values.DurationMS || stored.ISRC != values.ISRC || stored.MetadataJSON != values.MetadataJSON {
		var err error
		current, err = tx.UpsertTrack(ctx, values)
		if err != nil {
			return storage.ListenInput{}, err
		}
	}
	if err := updateTrackArtists(ctx, tx, current.ID, artistIDs); err != nil {
		return storage.ListenInput{}, err
	}
	return storage.ListenInput{
		OriginalTrackID: current.ID, AlbumID: albumID, PrimaryArtistID: nullableID(artistIDs[0]),
		ArtistIDs: artistIDs, DurationMS: uint32(track.DurationMS),
	}, nil
}

func updateTrackArtists(ctx context.Context, tx *storage.Tx, trackID int64, artistIDs []int64) error {
	stored, err := tx.ListTrackArtists(ctx, trackID)
	if err != nil {
		return err
	}
	if slices.EqualFunc(stored, artistIDs, func(artist storedb.Artist, id int64) bool {
		return artist.ID == id
	}) {
		return nil
	}
	return tx.ReplaceTrackArtists(ctx, trackID, artistIDs)
}

func storeAlbum(ctx context.Context, tx *storage.Tx, album spotify.Album, artists map[string]spotify.Artist) (int64, error) {
	stored, err := tx.GetAlbumBySpotifyID(ctx, album.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	name, cover, metadata := stored.Name, stored.CoverURL, stored.MetadataJSON
	if album.Name != "" {
		name = album.Name
	}
	for _, image := range album.Images {
		if image.URL != "" {
			cover = image.URL
			break
		}
	}
	if metadata == "" || metadata == "{}" {
		data, err := json.Marshal(struct {
			Type                 string          `json:"album_type,omitempty"`
			ReleaseDate          string          `json:"release_date,omitempty"`
			ReleaseDatePrecision string          `json:"release_date_precision,omitempty"`
			Images               []spotify.Image `json:"images,omitempty"`
		}{album.Type, album.ReleaseDate, album.ReleaseDatePrecision, album.Images})
		if err != nil {
			return 0, err
		}
		metadata = string(data)
	}
	if stored.ID == 0 || stored.Name != name || stored.CoverURL != cover || stored.MetadataJSON != metadata {
		stored, err = tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{
			SpotifyID: album.ID, Name: name, CoverURL: cover, MetadataJSON: metadata,
		})
		if err != nil {
			return 0, err
		}
	}
	var ids []int64
	for _, artist := range album.Artists {
		if artist.ID == "" {
			continue
		}
		id, err := storeArtist(ctx, tx, artist.ID, artists[artist.ID])
		if err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if len(ids) != 0 {
		return stored.ID, tx.ReplaceAlbumArtists(ctx, stored.ID, ids)
	}
	return stored.ID, nil
}

func storeArtist(ctx context.Context, tx *storage.Tx, id string, artist spotify.Artist) (int64, error) {
	stored, err := tx.GetArtistBySpotifyID(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	name, metadata := stored.Name, stored.MetadataJSON
	if artist.Name != "" {
		name = artist.Name
	}
	if metadata == "" || metadata == "{}" {
		data, err := json.Marshal(struct {
			Images     []spotify.Image          `json:"images,omitempty"`
			Genres     []string                 `json:"genres,omitempty"`
			Popularity *int                     `json:"popularity,omitempty"`
			Followers  *spotify.ArtistFollowers `json:"followers,omitempty"`
		}{artist.Images, artist.Genres, artist.Popularity, artist.Followers})
		if err != nil {
			return 0, err
		}
		metadata = string(data)
	}
	if stored.ID != 0 && stored.Name == name && stored.MetadataJSON == metadata {
		return stored.ID, nil
	}
	stored, err = tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: id, Name: name, MetadataJSON: metadata})
	return stored.ID, err
}
