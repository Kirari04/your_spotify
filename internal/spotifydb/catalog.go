package spotifydb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const catalogCheckedKey = "spotify_catalog_checked"

func (s *Store) MissingCatalog(ctx context.Context, candidates spotify.CatalogIDs) (spotify.CatalogIDs, error) {
	queries := s.db.Read()
	var missing spotify.CatalogIDs
	for _, id := range candidates.Tracks {
		track, err := queries.GetTrackBySpotifyID(ctx, id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			missing.Tracks = append(missing.Tracks, id)
		case err != nil:
			return spotify.CatalogIDs{}, err
		case !track.ISRC.Valid && !track.MergedInto.Valid && !catalogChecked(track.MetadataJSON):
			missing.Tracks = append(missing.Tracks, id)
		}
	}
	for _, id := range candidates.Artists {
		artist, err := queries.GetArtistBySpotifyID(ctx, id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			missing.Artists = append(missing.Artists, id)
		case err != nil:
			return spotify.CatalogIDs{}, err
		case artist.MetadataJSON == "{}" || artist.MetadataJSON == "":
			missing.Artists = append(missing.Artists, id)
		}
	}
	return missing, nil
}

func (i ingestionTx) UpsertArtist(ctx context.Context, artist spotify.Artist) error {
	metadata, err := json.Marshal(struct {
		Images     []spotify.Image          `json:"images,omitempty"`
		Genres     []string                 `json:"genres,omitempty"`
		Popularity *int                     `json:"popularity,omitempty"`
		Followers  *spotify.ArtistFollowers `json:"followers,omitempty"`
	}{artist.Images, artist.Genres, artist.Popularity, artist.Followers})
	if err != nil {
		return err
	}
	if string(metadata) == "{}" {
		metadata = []byte(`{"` + catalogCheckedKey + `":true}`)
	}
	if artist.Name == "" {
		// A definitive miss must preserve the name and any richer data
		// already available locally.
		stored, err := i.tx.GetArtistBySpotifyID(ctx, artist.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		artist.Name = stored.Name
		if stored.MetadataJSON != "" && stored.MetadataJSON != "{}" {
			metadata = []byte(stored.MetadataJSON)
		}
	}
	_, err = i.tx.UpsertArtist(ctx, storedb.UpsertArtistParams{
		SpotifyID: artist.ID, Name: artist.Name, MetadataJSON: string(metadata),
	})
	return err
}

func (i ingestionTx) UpsertTrack(ctx context.Context, track spotify.Track) (string, error) {
	albumID, err := i.upsertAlbum(ctx, track.Album)
	if err != nil {
		return "", err
	}
	artistIDs, err := i.upsertCredits(ctx, track.Artists)
	if err != nil {
		return "", err
	}
	existing, err := i.tx.GetTrackBySpotifyID(ctx, track.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	metadata, err := initialMetadata(existing.MetadataJSON, struct {
		DiscNumber  int  `json:"disc_number"`
		TrackNumber int  `json:"track_number"`
		Explicit    bool `json:"explicit"`
	}{track.DiscNumber, track.TrackNumber, track.Explicit})
	if err != nil {
		return "", err
	}
	if track.ISRCChecked && track.ISRC == "" && !existing.ISRC.Valid && !catalogChecked(metadata) {
		metadata, err = markCatalogChecked(metadata)
		if err != nil {
			return "", err
		}
	}
	stored, err := i.tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
		SpotifyID: track.ID, Name: track.Name, AlbumID: catalogID(albumID),
		DurationMS: int64(track.DurationMS), ISRC: optionalText(spotify.NormalizeISRC(track.ISRC)), MetadataJSON: metadata,
	})
	if err != nil {
		return "", err
	}
	if len(artistIDs) > 0 {
		if err := i.tx.ReplaceTrackArtists(ctx, stored.ID, artistIDs); err != nil {
			return "", err
		}
	}
	return i.canonicalTrack(ctx, stored)
}

func catalogChecked(metadata string) bool {
	var details struct {
		Checked bool `json:"spotify_catalog_checked"`
	}
	return json.Unmarshal([]byte(metadata), &details) == nil && details.Checked
}

func markCatalogChecked(metadata string) (string, error) {
	details := make(map[string]json.RawMessage)
	if err := json.Unmarshal([]byte(metadata), &details); err != nil || details == nil {
		// Older rows can contain valid JSON with a non-object shape.
		return metadata, nil
	}
	details[catalogCheckedKey] = json.RawMessage("true")
	encoded, err := json.Marshal(details)
	return string(encoded), err
}

func (i ingestionTx) canonicalTrack(ctx context.Context, track storedb.Track) (string, error) {
	if track.MergedInto.Valid {
		root, err := i.tx.GetTrack(ctx, track.MergedInto.Int64)
		return root.SpotifyID, err
	}
	if !track.ISRC.Valid {
		return track.SpotifyID, nil
	}
	matches, err := i.tx.ListTracksByISRC(ctx, track.ISRC)
	if err != nil {
		return "", err
	}
	// ListTracksByISRC orders by ID, so a recording keeps its oldest
	// available canonical track. Explicit links above stay authoritative.
	for _, match := range matches {
		if match.MergedInto.Valid {
			continue
		}
		if match.ID != track.ID {
			if err := i.tx.MergeTracks(ctx, track.ID, match.ID); err != nil {
				return "", err
			}
		}
		return match.SpotifyID, nil
	}
	return track.SpotifyID, nil
}

func (i ingestionTx) upsertAlbum(ctx context.Context, album spotify.Album) (int64, error) {
	existing, err := i.tx.GetAlbumBySpotifyID(ctx, album.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	metadata, err := initialMetadata(existing.MetadataJSON, struct {
		Type                 string          `json:"album_type,omitempty"`
		ReleaseDate          string          `json:"release_date,omitempty"`
		ReleaseDatePrecision string          `json:"release_date_precision,omitempty"`
		Images               []spotify.Image `json:"images,omitempty"`
	}{album.Type, album.ReleaseDate, album.ReleaseDatePrecision, album.Images})
	if err != nil {
		return 0, err
	}
	cover := existing.CoverURL
	for _, img := range album.Images {
		if img.URL != "" {
			cover = img.URL
			break
		}
	}
	name := album.Name
	if name == "" {
		name = existing.Name
	}
	stored, err := i.tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{
		SpotifyID: album.ID, Name: name, CoverURL: cover, MetadataJSON: metadata,
	})
	if err != nil {
		return 0, err
	}
	if len(album.Artists) > 0 {
		artists, err := i.upsertCredits(ctx, album.Artists)
		if err != nil {
			return 0, err
		}
		if err := i.tx.ReplaceAlbumArtists(ctx, stored.ID, artists); err != nil {
			return 0, err
		}
	}
	return stored.ID, nil
}

func (i ingestionTx) upsertCredits(ctx context.Context, credits []spotify.ArtistCredit) ([]int64, error) {
	ids := make([]int64, 0, len(credits))
	for _, credit := range credits {
		artist, err := i.tx.GetArtistBySpotifyID(ctx, credit.ID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && artist.Name == "" && credit.Name != "") {
			artist, err = i.tx.UpsertArtist(ctx, storedb.UpsertArtistParams{
				SpotifyID: credit.ID, Name: credit.Name, MetadataJSON: artist.MetadataJSON,
			})
		}
		if err != nil {
			return nil, err
		}
		ids = append(ids, artist.ID)
	}
	return ids, nil
}

func initialMetadata(stored string, details any) (string, error) {
	// A simplified Spotify response can omit richer metadata already stored.
	if stored != "" && stored != "{}" {
		return stored, nil
	}
	encoded, err := json.Marshal(details)
	return string(encoded), err
}
