package catalogrpc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type Service struct {
	db          *storage.Store
	requireUser func(context.Context) (int64, error)
	logger      *slog.Logger
}

func New(db *storage.Store, requireUser func(context.Context) (int64, error), logger *slog.Logger) *Service {
	return &Service{db: db, requireUser: requireUser, logger: logger}
}

func (s *Service) SearchCatalog(ctx context.Context, req *yourspotifyv1.SearchCatalogRequest) (*yourspotifyv1.SearchCatalogResponse, error) {
	owner, err := s.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	query := strings.TrimSpace(req.Query)
	if length := utf8.RuneCountInString(query); length < 3 || length > 64 || strings.ContainsRune(query, 0) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "search requires 3 to 64 characters")
	}

	// Quote the entire value as one FTS5 phrase, escaping embedded quotes.
	phrase := `"` + strings.ReplaceAll(query, `"`, `""`) + `"`
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var result yourspotifyv1.SearchCatalogResponse
	err = s.db.ReadStats(ctx, func(q *storedb.Queries) error {
		artists, err := q.SearchCatalogArtists(ctx, storedb.SearchCatalogArtistsParams{
			Query: query, Phrase: phrase, UserID: owner,
		})
		if err != nil {
			return err
		}
		result.Artists = artistEntries(artists)
		if req.ArtistsOnly {
			return nil
		}
		result.Tracks, err = searchTracks(ctx, q, storedb.SearchCatalogTracksParams{
			Query: query, Phrase: phrase, UserID: owner,
		})
		if err != nil {
			return err
		}
		result.Albums, err = searchAlbums(ctx, q, storedb.SearchCatalogAlbumsParams{
			Query: query, Phrase: phrase, UserID: owner,
		})
		return err
	})
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	return &result, nil
}

func (s *Service) ListBlacklistedArtists(ctx context.Context, _ *yourspotifyv1.ListBlacklistedArtistsRequest) (*yourspotifyv1.ListBlacklistedArtistsResponse, error) {
	owner, err := s.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	artists, err := s.db.Read().ListBlacklistedArtists(ctx, owner)
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	return &yourspotifyv1.ListBlacklistedArtistsResponse{Artists: artistEntries(artists)}, nil
}

func (s *Service) SetArtistBlacklist(ctx context.Context, req *yourspotifyv1.SetArtistBlacklistRequest) (*yourspotifyv1.SetArtistBlacklistResponse, error) {
	owner, err := s.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.ArtistId == "" || len(req.ArtistId) > 256 || strings.ContainsRune(req.ArtistId, 0) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid artist ID")
	}
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		id, err := tx.GetArtistForBlacklist(ctx, storedb.GetArtistForBlacklistParams{SpotifyID: req.ArtistId, UserID: owner})
		// Removing an absent setting is safe to retry, including when the artist
		// had no listens left and the setting was the only link to the owner.
		if errors.Is(err, sql.ErrNoRows) && !req.Blacklisted {
			return nil
		}
		if err != nil {
			return err
		}
		return tx.SetArtistBlacklisted(ctx, owner, id, req.Blacklisted)
	})
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	return &yourspotifyv1.SetArtistBlacklistResponse{}, nil
}

func (s *Service) rpcError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
		return connect.NewError(connect.CodeCanceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "catalog request timed out")
	case errors.Is(err, sql.ErrNoRows):
		return connect.NewError(connect.CodeNotFound, "artist not found in your listening history")
	default:
		s.logger.ErrorContext(ctx, "catalog request failed", "error", err)
		return connect.NewError(connect.CodeInternal, "could not complete catalog request")
	}
}

func artistEntries(artists []storedb.Artist) []*yourspotifyv1.CatalogEntry {
	result := make([]*yourspotifyv1.CatalogEntry, 0, len(artists))
	for _, artist := range artists {
		entry := &yourspotifyv1.CatalogEntry{Id: artist.SpotifyID, Name: artist.Name}
		var metadata struct {
			Images []struct {
				URL string `json:"url"`
			} `json:"images"`
		}
		if json.Unmarshal([]byte(artist.MetadataJSON), &metadata) == nil {
			for _, image := range metadata.Images {
				if image.URL != "" {
					entry.ImageUrl = image.URL
					break
				}
			}
		}
		result = append(result, entry)
	}
	return result
}

func searchTracks(ctx context.Context, q *storedb.Queries, params storedb.SearchCatalogTracksParams) ([]*yourspotifyv1.CatalogEntry, error) {
	rows, err := q.SearchCatalogTracks(ctx, params)
	if err != nil {
		return nil, err
	}
	result := make([]*yourspotifyv1.CatalogEntry, 0, len(rows))
	covers := make(map[int64]string)
	for _, track := range rows {
		artists, err := q.ListTrackArtists(ctx, track.ID)
		if err != nil {
			return nil, err
		}
		entry := &yourspotifyv1.CatalogEntry{Id: track.SpotifyID, Name: track.Name, Subtitle: names(artists)}
		if track.AlbumID.Valid {
			id := track.AlbumID.Int64
			cover, ok := covers[id]
			if !ok {
				album, err := q.GetStatsAlbumByID(ctx, id)
				if err != nil {
					return nil, err
				}
				cover = album.CoverURL
				covers[id] = cover
			}
			entry.ImageUrl = cover
		}
		result = append(result, entry)
	}
	return result, nil
}

func searchAlbums(ctx context.Context, q *storedb.Queries, params storedb.SearchCatalogAlbumsParams) ([]*yourspotifyv1.CatalogEntry, error) {
	rows, err := q.SearchCatalogAlbums(ctx, params)
	if err != nil {
		return nil, err
	}
	result := make([]*yourspotifyv1.CatalogEntry, 0, len(rows))
	for _, album := range rows {
		artists, err := q.ListAlbumArtists(ctx, album.ID)
		if err != nil {
			return nil, err
		}
		result = append(result, &yourspotifyv1.CatalogEntry{
			Id: album.SpotifyID, Name: album.Name, Subtitle: names(artists), ImageUrl: album.CoverURL,
		})
	}
	return result, nil
}

func names(artists []storedb.Artist) string {
	names := make([]string, 0, len(artists))
	for _, artist := range artists {
		if artist.Name != "" {
			names = append(names, artist.Name)
		}
	}
	return strings.Join(names, ", ")
}
