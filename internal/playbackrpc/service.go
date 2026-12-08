package playbackrpc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/spotify"
)

const (
	playlistPageSize  = 50
	maxPlaylistOffset = 100_000
	playlistBatchSize = 100
	maxAppendTracks   = 500
	maxPlaybackTracks = 100
	maxPlaylistName   = 100
)

var (
	spotifyID                  = regexp.MustCompile(`^[a-zA-Z0-9]{22}$`)
	errInvalidPlaylistResponse = errors.New("invalid Spotify playlist response")
)

type Service struct {
	client       *spotify.Client
	resolveOwner func(context.Context) (string, error)
	players      playerCache
	now          func() time.Time
}

// New uses a resolver that reads the Spotify ID of the authenticated session owner.
func New(client *spotify.Client, resolveOwner func(context.Context) (string, error)) *Service {
	return &Service{client: client, resolveOwner: resolveOwner, now: time.Now}
}

func (s *Service) owner(ctx context.Context) (string, error) {
	owner, err := s.resolveOwner(ctx)
	if err != nil {
		return "", err
	}
	if owner == "" {
		return "", connect.NewError(connect.CodeUnauthenticated, "Sign in with Spotify to continue.")
	}
	return owner, nil
}

func (s *Service) PlayTracks(ctx context.Context, req *yourspotifyv1.PlayTracksRequest) (*yourspotifyv1.PlayTracksResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	body, err := trackURIs(req.GetTrackIds(), maxPlaybackTracks)
	if err != nil {
		return nil, err
	}
	dispatched, err := s.client.DoWithDispatch(ctx, owner, http.MethodPut, "/me/player/play", body, nil, playerWriteOptions())
	if dispatched {
		s.players.forget(owner, s.now())
	}
	if err != nil {
		return nil, providerError(ctx, playTracks, err, dispatched, 0)
	}
	return &yourspotifyv1.PlayTracksResponse{}, nil
}

func (s *Service) ListPlaylists(ctx context.Context, req *yourspotifyv1.ListPlaylistsRequest) (*yourspotifyv1.ListPlaylistsResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	offset := req.GetOffset()
	if offset > maxPlaylistOffset {
		return nil, connect.NewError(connect.CodeInvalidArgument, "Playlist offset must be at most 100000.")
	}
	var page struct {
		Items []spotifyPlaylist `json:"items"`
		Next  string            `json:"next"`
	}
	path := fmt.Sprintf("/me/playlists?limit=%d&offset=%d", playlistPageSize, offset)
	opts := spotify.RequestOptions{Source: spotify.SourceOther, Priority: spotify.PriorityHigh, RedactRateLimitDetails: true}
	dispatched, err := s.client.DoWithDispatch(ctx, owner, http.MethodGet, path, nil, &page, opts)
	if err != nil {
		return nil, providerError(ctx, listPlaylists, err, dispatched, 0)
	}
	if page.Items == nil {
		return nil, providerError(ctx, listPlaylists, errInvalidPlaylistResponse, true, 0)
	}
	next, err := nextPlaylistOffset(page.Next, offset)
	if err != nil {
		return nil, providerError(ctx, listPlaylists, err, true, 0)
	}
	response := &yourspotifyv1.ListPlaylistsResponse{NextOffset: next}
	for _, playlist := range page.Items {
		if playlist.Owner.ID == owner && spotifyID.MatchString(playlist.ID) {
			response.Playlists = append(response.Playlists, playlist.message())
		}
	}
	return response, nil
}

func (s *Service) CreatePlaylist(ctx context.Context, req *yourspotifyv1.CreatePlaylistRequest) (*yourspotifyv1.CreatePlaylistResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.GetName())
	if name == "" || utf8.RuneCountInString(name) > maxPlaylistName {
		return nil, connect.NewError(connect.CodeInvalidArgument, "Enter a playlist name between 1 and 100 characters.")
	}
	public := true
	if req.Public != nil {
		public = req.GetPublic()
	}
	body := struct {
		Name   string `json:"name"`
		Public bool   `json:"public"`
	}{Name: name, Public: public}
	var playlist spotifyPlaylist
	dispatched, err := s.client.DoWithDispatch(ctx, owner, http.MethodPost, "/me/playlists", body, &playlist, writeOptions())
	if err != nil {
		return nil, providerError(ctx, createPlaylist, err, dispatched, 0)
	}
	if !spotifyID.MatchString(playlist.ID) {
		return nil, providerError(ctx, createPlaylist, errInvalidPlaylistResponse, true, 0)
	}
	return &yourspotifyv1.CreatePlaylistResponse{Playlist: playlist.message()}, nil
}

func (s *Service) AddTracksToPlaylist(ctx context.Context, req *yourspotifyv1.AddTracksToPlaylistRequest) (*yourspotifyv1.AddTracksToPlaylistResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	id := req.GetPlaylistId()
	if !spotifyID.MatchString(id) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "Enter a valid Spotify playlist ID.")
	}
	body, err := trackURIs(req.GetTrackIds(), maxAppendTracks)
	if err != nil {
		return nil, err
	}
	path := "/playlists/" + id + "/items"
	opts := writeOptions()
	confirmed := 0
	for batch := range slices.Chunk(body.URIs, playlistBatchSize) {
		dispatched, err := s.client.DoWithDispatch(ctx, owner, http.MethodPost, path, uriList{URIs: batch}, nil, opts)
		if err != nil {
			return nil, providerError(ctx, appendTracks, err, dispatched, confirmed)
		}
		confirmed += len(batch)
		// Follow-up batches join the back of the normal queue.
		opts.Priority = spotify.PriorityNormal
	}
	return &yourspotifyv1.AddTracksToPlaylistResponse{AddedCount: uint32(confirmed)}, nil
}

func writeOptions() spotify.RequestOptions {
	return spotify.RequestOptions{
		Source: spotify.SourceOther, Priority: spotify.PriorityHigh, NoRetry429: true, RedactRateLimitDetails: true,
	}
}

type uriList struct {
	URIs []string `json:"uris"`
}

func trackURIs(ids []string, limit int) (uriList, error) {
	if len(ids) == 0 || len(ids) > limit {
		return uriList{}, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("Select between 1 and %d Spotify tracks.", limit))
	}
	uris := make([]string, len(ids))
	for i, id := range ids {
		if !spotifyID.MatchString(id) {
			return uriList{}, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("Track %d has an invalid Spotify ID.", i+1))
		}
		uris[i] = "spotify:track:" + id
	}
	return uriList{URIs: uris}, nil
}

type spotifyPlaylist struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Public *bool  `json:"public"`
	Owner  struct {
		ID string `json:"id"`
	} `json:"owner"`
}

func (p spotifyPlaylist) message() *yourspotifyv1.Playlist {
	return &yourspotifyv1.Playlist{
		Id: p.ID, Name: p.Name, Public: p.Public,
		SpotifyUrl: "https://open.spotify.com/playlist/" + p.ID,
	}
}

func nextPlaylistOffset(next string, current uint32) (*uint32, error) {
	if next == "" {
		return nil, nil
	}
	// Rebuild the next request against /me/playlists using only the offset.
	link, err := url.Parse(next)
	if err != nil {
		return nil, errInvalidPlaylistResponse
	}
	value, err := strconv.ParseUint(link.Query().Get("offset"), 10, 32)
	if err != nil || value <= uint64(current) || value > maxPlaylistOffset {
		return nil, errInvalidPlaylistResponse
	}
	offset := uint32(value)
	return &offset, nil
}
