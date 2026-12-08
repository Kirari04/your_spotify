package statisticsrpc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/albumtracks"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type albumProvider interface {
	AlbumTracks(context.Context, string, string) ([]spotify.Track, error)
	TrackISRC(context.Context, string, string) (string, error)
}

// WithAlbumProvider enables on-demand enrichment for signed-in listeners.
func WithAlbumProvider(provider albumProvider) Option {
	return func(s *Service) { s.albums.provider = provider }
}

type albumRequests struct {
	provider albumProvider
	active   sync.Map
	slots    chan struct{}
}

type albumListing struct {
	response *v1.GetAlbumTracklistResponse
	record   storedb.AlbumTracklist
	albumID  int64
	pending  bool
}

func (s *Service) GetAlbumTracklist(ctx context.Context, req *v1.GetAlbumTracklistRequest) (*v1.GetAlbumTracklistResponse, error) {
	// A full release can require several paced provider requests. The ordinary
	// detail RPC runs independently and keeps its shorter read deadline.
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	user, shared, err := s.statisticsUser(ctx)
	if err != nil {
		return nil, err
	}
	id := req.GetAlbumId()
	if strings.TrimSpace(id) == "" || len(id) > 128 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "valid album ID is required")
	}
	data, err := s.albumTracklist(ctx, user, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, "album not found")
	}
	if err != nil {
		return nil, queryError(ctx, "read album tracklist", err)
	}
	if shared || s.albums.provider == nil || (!data.pending && data.response.Complete) {
		return data.response, nil
	}

	owner, err := s.db.Read().GetUser(ctx, user)
	if err != nil {
		return nil, queryError(ctx, "read album tracklist owner", err)
	}
	if owner.SpotifyReauthRequired {
		return data.response, nil
	}
	// The listening snapshot is closed before making any Spotify requests.
	fetchCtx, stop := context.WithTimeout(ctx, 50*time.Second)
	defer stop()
	if err := s.refreshAlbumTracklist(fetchCtx, owner.SpotifyID, id, data); err != nil && fetchCtx.Err() == nil {
		var provider *spotify.HTTPError
		if errors.As(err, &provider) {
			slog.DebugContext(ctx, "Spotify album tracklist unavailable", "status", provider.StatusCode)
		} else {
			slog.DebugContext(ctx, "Spotify album tracklist unavailable", "error_type", fmt.Sprintf("%T", err))
		}
	}
	if ctx.Err() != nil {
		return nil, queryError(ctx, "load album tracklist", ctx.Err())
	}
	fresh, err := s.albumTracklist(ctx, user, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, "album not found")
	}
	if err != nil {
		return nil, queryError(ctx, "read refreshed album tracklist", err)
	}
	return fresh.response, nil
}

func (s *Service) albumTracklist(ctx context.Context, user int64, spotifyID string) (albumListing, error) {
	var data albumListing
	err := s.db.ReadStats(ctx, func(q *storedb.Queries) error {
		album, err := q.GetAlbumBySpotifyID(ctx, spotifyID)
		if err != nil {
			return err
		}
		hasHistory, err := q.HasStatsDetailListens(ctx, storedb.StatsDetailScope{
			UserID: user, Kind: "album", ItemID: album.ID, FirstMS: math.MinInt64, LastMS: math.MaxInt64,
		})
		if err != nil {
			return err
		}
		if !hasHistory {
			return sql.ErrNoRows
		}
		data.albumID = album.ID
		data.response = &v1.GetAlbumTracklistResponse{}
		cached, err := q.GetAlbumTracklist(ctx, album.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return listLocalAlbumTracks(ctx, q, album.ID, data.response)
		}
		if err != nil {
			return err
		}
		data.record = cached
		data.response.Complete = true
		entries, err := albumtracks.Parse(cached.EntriesJSON)
		if err != nil {
			return err
		}
		ids, err := albumtracks.Resolve(ctx, q, entries)
		if err != nil {
			return err
		}
		for i, entry := range entries {
			if entry.TrackID == "" {
				continue
			}
			row := &v1.AlbumTracklistEntry{
				Id: entry.TrackID, Name: entry.Name, Disc: trackNumber(entry.Disc),
				Number: trackNumber(entry.Number), DurationMs: uint64(max(entry.Duration, 0)),
			}
			artists := entry.Artists
			if len(artists) == 0 && entry.ArtistID != "" {
				artists = []spotify.ArtistCredit{{ID: entry.ArtistID}}
				artist, err := q.GetArtistBySpotifyID(ctx, entry.ArtistID)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				artists[0].Name = artist.Name
			}
			for _, artist := range artists {
				row.Artists = append(row.Artists, &v1.ArtistCredit{Id: artist.ID, Name: artist.Name})
			}
			if id := ids[i]; id != 0 {
				track, err := q.GetTrack(ctx, id)
				if err != nil {
					return err
				}
				row.RecordingId = track.SpotifyID
			} else if !entry.ISRCLookedUp && entry.ISRC == nil && entry.ArtistID != "" {
				data.pending = true
			}
			data.response.Tracks = append(data.response.Tracks, row)
		}
		return nil
	})
	return data, err
}

func trackNumber(n int64) uint32 { return uint32(min(max(n, 0), math.MaxUint32)) }

func listLocalAlbumTracks(ctx context.Context, q *storedb.Queries, album int64, out *v1.GetAlbumTracklistResponse) error {
	tracks, err := q.ListLocalAlbumTracks(ctx, sql.NullInt64{Int64: album, Valid: true})
	if err != nil {
		return err
	}
	for _, track := range tracks {
		id := track.SpotifyID
		if track.MergedInto.Valid {
			canonical, err := q.GetTrack(ctx, track.MergedInto.Int64)
			if err != nil {
				return err
			}
			id = canonical.SpotifyID
		}
		row := &v1.AlbumTracklistEntry{
			Id: track.SpotifyID, Name: track.Name, RecordingId: id, Disc: trackNumber(track.Disc),
			Number: trackNumber(track.TrackNumber), DurationMs: uint64(track.DurationMS),
		}
		artists, err := q.ListTrackArtists(ctx, track.ID)
		if err != nil {
			return err
		}
		for _, artist := range artists {
			row.Artists = append(row.Artists, &v1.ArtistCredit{Id: artist.SpotifyID, Name: artist.Name})
		}
		out.Tracks = append(out.Tracks, row)
	}
	return nil
}

func (s *Service) refreshAlbumTracklist(ctx context.Context, owner, id string, data albumListing) error {
	done := make(chan struct{})
	if waiting, exists := s.albums.active.LoadOrStore(data.albumID, done); exists {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-waiting.(chan struct{}):
			return nil
		}
	}
	defer func() {
		s.albums.active.Delete(data.albumID)
		close(done)
	}()
	select {
	case s.albums.slots <- struct{}{}:
		defer func() { <-s.albums.slots }()
	default:
		// Tracklist enrichment is optional. Leave queue capacity for playback and polling.
		return nil
	}
	record, err := s.db.Read().GetAlbumTracklist(ctx, data.albumID)
	if errors.Is(err, sql.ErrNoRows) {
		record, err = s.fetchAlbumTracklist(ctx, owner, id, data.albumID)
	}
	if err != nil {
		return err
	}
	return s.lookupAlbumISRCs(ctx, owner, record)
}

func (s *Service) fetchAlbumTracklist(ctx context.Context, owner, id string, album int64) (storedb.AlbumTracklist, error) {
	tracks, err := s.albums.provider.AlbumTracks(ctx, owner, id)
	if err != nil {
		var response *spotify.HTTPError
		if !errors.As(err, &response) || response.StatusCode != http.StatusNotFound {
			return storedb.AlbumTracklist{}, err
		}
		// A market-specific 404 may still be fetchable by a later listener.
		return storedb.AlbumTracklist{}, nil
	}
	entries := make([]albumtracks.Entry, 0, len(tracks))
	for _, track := range tracks {
		entry := albumtracks.Entry{
			TrackID: track.ID, Name: track.Name, Disc: int64(track.DiscNumber), Number: int64(track.TrackNumber),
			Duration: int64(track.DurationMS), Artists: track.Artists,
		}
		if len(track.Artists) != 0 {
			entry.ArtistID = track.Artists[0].ID
		}
		entries = append(entries, entry)
	}
	payload, err := json.Marshal(entries)
	if err != nil {
		return storedb.AlbumTracklist{}, err
	}
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		return tx.PutAlbumTracklist(ctx, storedb.PutAlbumTracklistParams{
			AlbumID: album, EntriesJSON: string(payload), FetchedAtMS: time.Now().UnixMilli(),
		})
	})
	if err != nil {
		return storedb.AlbumTracklist{}, err
	}
	return s.db.Read().GetAlbumTracklist(ctx, album)
}

func (s *Service) lookupAlbumISRCs(ctx context.Context, owner string, album storedb.AlbumTracklist) error {
	if album.AlbumID == 0 {
		return nil
	}
	entries, err := albumtracks.Parse(album.EntriesJSON)
	if err != nil {
		return err
	}
	queries := s.db.Read()
	ids, err := albumtracks.Resolve(ctx, queries, entries)
	if err != nil {
		return err
	}
	var candidates []int
	artists := make(map[string]bool)
	for i, entry := range entries {
		if ids[i] == 0 && !entry.ISRCLookedUp && entry.ISRC == nil && entry.ArtistID != "" && entry.TrackID != "" {
			candidates = append(candidates, i)
			artists[entry.ArtistID] = true
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	artistIDs := make([]string, 0, len(artists))
	for id := range artists {
		artistIDs = append(artistIDs, id)
	}
	raw, err := json.Marshal(artistIDs)
	if err != nil {
		return err
	}
	rows, err := queries.ListAlbumTracklistISRCCandidates(ctx, string(raw))
	if err != nil {
		return err
	}
	type key struct{ artist, name string }
	similar := make(map[key]bool, len(rows))
	for _, row := range rows {
		similar[key{row.ArtistID, albumtracks.SimilarTitle(row.Name)}] = true
	}
	previous := album.EntriesJSON
	count := 0
	for _, i := range candidates {
		entry := &entries[i]
		if !similar[key{entry.ArtistID, albumtracks.SimilarTitle(entry.Name)}] {
			continue
		}
		code, err := s.albums.provider.TrackISRC(ctx, owner, entry.TrackID)
		if err != nil {
			return err
		}
		entry.ISRCLookedUp = true
		if code = spotify.NormalizeISRC(code); code != "" {
			entry.ISRC = &code
		}
		payload, err := json.Marshal(entries)
		if err != nil {
			return err
		}
		if err := s.db.Write(ctx, func(tx *storage.Tx) error {
			return tx.UpdateAlbumTracklistEntries(ctx, storedb.UpdateAlbumTracklistEntriesParams{
				AlbumID: album.AlbumID, EntriesJSON: string(payload), PreviousEntries: previous,
			})
		}); err != nil {
			return err
		}
		previous = string(payload)
		count++
		if count == 4 {
			break
		}
	}
	return nil
}
