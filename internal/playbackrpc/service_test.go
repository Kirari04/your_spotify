package playbackrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/spotify"
)

const fixtureOwner = "spotify-user"
const fixturePlaylist = "3cEYpjA9oz9GiPac4AsH4n"

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type fixtureStore struct {
	t *testing.T
}

func (fixtureStore) LoadBlock(context.Context) (spotify.Block, error) {
	return spotify.Block{}, nil
}

func (fixtureStore) ReadBudget(context.Context, time.Time) (spotify.BudgetRecords, error) {
	return spotify.BudgetRecords{}, errors.New("owner actions should not check the background budget")
}

func (s fixtureStore) RecordRequest(_ context.Context, event spotify.RequestEvent) error {
	want := spotify.SourceOther
	if strings.HasPrefix(event.Endpoint, "/me/player") {
		want = spotify.SourcePlayer
	}
	if event.Source != want {
		s.t.Errorf("request source for %s = %q", event.Endpoint, event.Source)
	}
	return nil
}

func (s fixtureStore) LoadCredentials(_ context.Context, owner string) (spotify.Credentials, error) {
	if owner != fixtureOwner {
		return spotify.Credentials{}, fmt.Errorf("unexpected owner %q", owner)
	}
	return spotify.Credentials{AccessToken: "fixture-token", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func (fixtureStore) CompareAndSwapCredentials(context.Context, string, spotify.Credentials, spotify.Credentials) (bool, error) {
	return false, errors.New("unexpected credentials update")
}

func fixtureService(t *testing.T, transport fixtureTransport) *Service {
	t.Helper()
	ctx := t.Context()
	store := fixtureStore{t}
	queue, err := spotify.NewQueue(ctx, store, fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.spotify.com" || req.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("Spotify request did not use the expected provider and owner credentials")
		}
		return transport(req)
	}), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := queue.Drain(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return New(spotify.NewClient(queue, store, spotify.OAuthConfig{}), func(context.Context) (string, error) {
		return fixtureOwner, nil
	})
}

func fixtureResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func fixtureTracks(count int) []string {
	ids := make([]string, count)
	for i := range ids {
		ids[i] = fmt.Sprintf("%022d", i)
	}
	return ids
}

func TestListPlaylistsUsesOwnedResultsAndSpotifyOffsets(t *testing.T) {
	s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/v1/me/playlists" || req.URL.Query().Get("limit") != "50" {
			t.Errorf("unexpected request %s %s", req.Method, req.URL)
		}
		switch req.URL.Query().Get("offset") {
		case "0":
			return fixtureResponse(200, `{"next":"https://other.invalid/private?offset=50&limit=1","items":[
				{"id":"0000000000000000000001","name":"Followed","owner":{"id":"different-user"}},null]}`), nil
		case "50":
			return fixtureResponse(200, `{"next":null,"items":[
				{"id":"3cEYpjA9oz9GiPac4AsH4n","name":"Owned","public":false,"owner":{"id":"spotify-user"}}]}`), nil
		default:
			return nil, errors.New("unexpected offset")
		}
	})
	first, err := s.ListPlaylists(t.Context(), &yourspotifyv1.ListPlaylistsRequest{})
	if err != nil || len(first.GetPlaylists()) != 0 || first.GetNextOffset() != 50 {
		t.Fatalf("first page = %v, %v", first, err)
	}
	second, err := s.ListPlaylists(t.Context(), &yourspotifyv1.ListPlaylistsRequest{Offset: first.GetNextOffset()})
	if err != nil || len(second.GetPlaylists()) != 1 || second.NextOffset != nil {
		t.Fatalf("second page = %v, %v", second, err)
	}
	playlist := second.Playlists[0]
	if playlist.Id != fixturePlaylist || playlist.Name != "Owned" || playlist.Public == nil || *playlist.Public ||
		playlist.SpotifyUrl != "https://open.spotify.com/playlist/"+fixturePlaylist {
		t.Fatalf("owned playlist = %v", playlist)
	}
}

func TestCreatePlaylistDefaultsToPublicAndAcceptsPrivate(t *testing.T) {
	for _, public := range []bool{true, false} {
		t.Run(strconv.FormatBool(public), func(t *testing.T) {
			s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPost || req.URL.RequestURI() != "/v1/me/playlists" {
					t.Errorf("unexpected request %s %s", req.Method, req.URL)
				}
				var body struct {
					Name   string
					Public *bool
				}
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Name != "Listening" || body.Public == nil || *body.Public != public {
					t.Errorf("create body = %+v, %v", body, err)
				}
				return fixtureResponse(201, fmt.Sprintf(`{"id":%q,"name":"Listening","public":%t}`, fixturePlaylist, public)), nil
			})
			request := &yourspotifyv1.CreatePlaylistRequest{Name: " Listening "}
			if !public {
				request.Public = &public
			}
			result, err := s.CreatePlaylist(t.Context(), request)
			playlist := result.GetPlaylist()
			if err != nil || playlist.GetId() != fixturePlaylist || playlist.Public == nil || playlist.GetPublic() != public {
				t.Fatalf("create result = %v, %v", result, err)
			}
		})
	}
}

func TestAppendKeepsOrderAndChunksTracks(t *testing.T) {
	ids := fixtureTracks(201)
	ids[100] = ids[99]
	var sizes []int
	var uris []string
	s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
		batch := readTrackURIs(t, req, http.MethodPost, "/v1/playlists/"+fixturePlaylist+"/items")
		sizes = append(sizes, len(batch))
		uris = append(uris, batch...)
		return fixtureResponse(201, `{"snapshot_id":"fixture"}`), nil
	})
	result, err := s.AddTracksToPlaylist(t.Context(), &yourspotifyv1.AddTracksToPlaylistRequest{PlaylistId: fixturePlaylist, TrackIds: ids})
	if err != nil || result.GetAddedCount() != 201 || !slices.Equal(sizes, []int{100, 100, 1}) || len(uris) != len(ids) {
		t.Fatalf("append result = %v, batch sizes = %v, URIs = %d, error = %v", result, sizes, len(uris), err)
	}
	for i, id := range ids {
		if uris[i] != "spotify:track:"+id {
			t.Fatalf("URI at index %d = %q", i, uris[i])
		}
	}
}

func TestCreateFailureIncludesDispatchOutcome(t *testing.T) {
	for _, dispatched := range []bool{false, true} {
		failure := providerError(t.Context(), createPlaylist, &spotify.HTTPError{StatusCode: http.StatusBadGateway}, dispatched, 0)
		if failure.Code() != connect.CodeUnavailable || len(failure.Details()) != 1 {
			t.Fatalf("create failure = %v", failure)
		}
		detail, err := connectproto.UnmarshalErrorDetail(failure.Details()[0])
		outcome, ok := detail.(*yourspotifyv1.PlaylistCreateOutcome)
		if err != nil || !ok || outcome.OutcomeUncertain != dispatched {
			t.Fatalf("create outcome = %v, %v", detail, err)
		}
	}
}

func TestAppendStopsWithoutReplayingOnFailures(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		wantCode  connect.Code
		uncertain bool
		message   string
	}{
		{"transport", 0, connect.CodeUnavailable, true, "Check the playlist"},
		{"upstream 5xx", 502, connect.CodeUnavailable, true, "Check the playlist"},
		{"permission", 403, connect.CodePermissionDenied, false, "playlist you can edit"},
		{"stale grant", 401, connect.CodeUnauthenticated, false, "Reconnect"},
		{"missing playlist", 404, connect.CodeNotFound, false, "Reload your playlists"},
		{"short rate limit", 429, connect.CodeResourceExhausted, false, "Try again after"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts := 0
			s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
				attempts++
				if attempts == 1 {
					return fixtureResponse(201, "{}"), nil
				}
				if tc.status == 0 {
					return nil, errors.New("private upstream failure: fixture-secret")
				}
				res := fixtureResponse(tc.status, `{"error":{"message":"fixture-secret"}}`)
				res.Header.Set("Retry-After", "0")
				return res, nil
			})
			_, err := s.AddTracksToPlaylist(t.Context(), &yourspotifyv1.AddTracksToPlaylistRequest{
				PlaylistId: fixturePlaylist, TrackIds: fixtureTracks(201),
			})
			rpcErr, ok := errors.AsType[*connect.Error](err)
			if !ok || rpcErr.Code() != tc.wantCode || attempts != 2 || !strings.Contains(rpcErr.Message(), tc.message) ||
				strings.Contains(rpcErr.Message(), "fixture-secret") || len(rpcErr.Details()) != 1 {
				t.Fatalf("append failed with %v after %d attempts", err, attempts)
			}
			detail, err := connectproto.UnmarshalErrorDetail(rpcErr.Details()[0])
			progress, ok := detail.(*yourspotifyv1.PlaylistAppendProgress)
			if err != nil || !ok || progress.AddedCount != 100 || progress.OutcomeUncertain != tc.uncertain {
				t.Fatalf("progress = %v, %v", detail, err)
			}
		})
	}
}

func TestPlayTracksTargetsActiveDevice(t *testing.T) {
	ids := fixtureTracks(2)
	s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
		got := readTrackURIs(t, req, http.MethodPut, "/v1/me/player/play")
		if !slices.Equal(got, []string{"spotify:track:" + ids[0], "spotify:track:" + ids[1]}) {
			t.Errorf("play URIs = %v", got)
		}
		return fixtureResponse(204, ""), nil
	})
	if _, err := s.PlayTracks(t.Context(), &yourspotifyv1.PlayTracksRequest{TrackIds: ids}); err != nil {
		t.Fatal(err)
	}
}

func TestPlaybackNoActiveDevice(t *testing.T) {
	s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
		return fixtureResponse(404, `{"error":{"reason":"NO_ACTIVE_DEVICE","message":"fixture-secret"}}`), nil
	})
	_, err := s.PlayTracks(t.Context(), &yourspotifyv1.PlayTracksRequest{TrackIds: fixtureTracks(1)})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "start playing") || strings.Contains(err.Error(), "fixture-secret") {
		t.Fatalf("play error = %v", err)
	}
}

func TestUnauthenticatedAndInvalidAppendAreUnsent(t *testing.T) {
	noSession := New(nil, func(context.Context) (string, error) { return "", nil })
	_, err := noSession.ListPlaylists(t.Context(), &yourspotifyv1.ListPlaylistsRequest{})
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("no session error = %v", err)
	}

	s := New(nil, func(context.Context) (string, error) { return fixtureOwner, nil })
	_, err = s.AddTracksToPlaylist(t.Context(), &yourspotifyv1.AddTracksToPlaylistRequest{
		PlaylistId: fixturePlaylist, TrackIds: append(fixtureTracks(100), "spotify:track:invalid"),
	})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid track error = %v", err)
	}
}

func readTrackURIs(t *testing.T, req *http.Request, method, uri string) []string {
	t.Helper()
	defer req.Body.Close()
	if req.Method != method || req.URL.RequestURI() != uri {
		t.Errorf("unexpected request %s %s", req.Method, req.URL)
	}
	var body uriList
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Error(err)
	}
	return body.URIs
}
