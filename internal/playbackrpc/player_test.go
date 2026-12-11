package playbackrpc

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
)

const fixturePlayback = `{
	"device": {"id": "device-secret", "is_active": true, "is_restricted": false, "name": "Kitchen", "type": "Speaker", "volume_percent": 35, "supports_volume": true},
	"repeat_state": "context", "shuffle_state": true, "progress_ms": 61000, "is_playing": true,
	"currently_playing_type": "track",
	"actions": {"disallows": {"resuming": true, "skipping_prev": true}},
	"item": {
		"type": "track", "id": "4uLU6hMCjMI75M1A2tKUQC", "name": "Fixture Song", "duration_ms": 200000,
		"artists": [{"id": "0000000000000000000001", "name": "First"}, {"id": "bad", "name": "Second"}],
		"album": {"id": "0000000000000000000002", "name": "Fixture Album", "images": [
			{"url": "https://i.scdn.co/image/large", "width": 640, "height": 640},
			{"url": "https://i.scdn.co/image/medium", "width": 300, "height": 300},
			{"url": "https://i.scdn.co/image/small", "width": 64, "height": 64}
		]}
	}
}`

func TestGetPlayerMapsTrackPlayback(t *testing.T) {
	s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/v1/me/player" || req.URL.Query().Get("additional_types") != "episode" {
			t.Errorf("unexpected request %s %s", req.Method, req.URL)
		}
		return fixtureResponse(200, fixturePlayback), nil
	})
	s.now = func() time.Time { return time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC) }
	res, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{})
	if err != nil {
		t.Fatal(err)
	}
	state := res.GetState()
	device, item := state.GetDevice(), state.GetItem()
	if device.GetName() != "Kitchen" || device.GetVolumePercent() != 35 || !device.GetSupportsVolume() || device.GetRestricted() {
		t.Errorf("device = %v", device)
	}
	if !state.Playing || state.ProgressMs != 61000 || !state.Shuffle || state.Repeat != yourspotifyv1.RepeatMode_REPEAT_MODE_CONTEXT {
		t.Errorf("state = %v", state)
	}
	if !state.Disallows.Resuming || !state.Disallows.SkippingPrev || state.Disallows.Pausing || state.Disallows.SkippingNext {
		t.Errorf("disallows = %v", state.Disallows)
	}
	if item.Kind != yourspotifyv1.PlayerItemKind_PLAYER_ITEM_KIND_TRACK || item.Id != "4uLU6hMCjMI75M1A2tKUQC" ||
		item.DurationMs != 200000 || item.AlbumId != "0000000000000000000002" || item.AlbumName != "Fixture Album" ||
		item.CoverUrl != "https://i.scdn.co/image/medium" || item.SpotifyUrl != "https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC" {
		t.Errorf("item = %v", item)
	}
	if len(item.Artists) != 2 || item.Artists[0].Id != "0000000000000000000001" || item.Artists[1].Id != "" || item.Artists[1].Name != "Second" {
		t.Errorf("artists = %v", item.Artists)
	}
}

func TestGetPlayerMapsEpisodesAdsAndIdleAccounts(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		check      func(*yourspotifyv1.PlayerState) bool
	}{
		{"no active device", "", 204, func(state *yourspotifyv1.PlayerState) bool { return state == nil }},
		{"episode", `{"device":{"name":"Phone","type":"Smartphone","volume_percent":null},"is_playing":false,"progress_ms":999999,
			"currently_playing_type":"episode","item":{"type":"episode","id":"0000000000000000000003","name":"Episode","duration_ms":5000,
			"images":[],"show":{"name":"Show","images":[{"url":"http://insecure.test/x","width":640},{"url":"https://i.scdn.co/image/show","width":64}]}}}`,
			200, func(state *yourspotifyv1.PlayerState) bool {
				item := state.GetItem()
				return state.Device.VolumePercent == nil && state.ProgressMs == 5000 && !state.Playing &&
					item.Kind == yourspotifyv1.PlayerItemKind_PLAYER_ITEM_KIND_EPISODE && item.AlbumName == "Show" &&
					item.CoverUrl == "https://i.scdn.co/image/show" && item.SpotifyUrl == "https://open.spotify.com/episode/0000000000000000000003"
			}},
		{"ad", `{"device":{"name":"Phone","type":"Smartphone","is_restricted":true},"is_playing":true,"currently_playing_type":"ad","item":null}`,
			200, func(state *yourspotifyv1.PlayerState) bool {
				return state.Device.Restricted && state.GetItem().GetKind() == yourspotifyv1.PlayerItemKind_PLAYER_ITEM_KIND_AD
			}},
		{"local file", `{"device":{"name":"Desk"},"currently_playing_type":"track","item":{"type":"track","id":null,"is_local":true,"name":"Demo","artists":[{"id":null,"name":"Me"}],"album":{"name":"Local","images":[]}}}`,
			200, func(state *yourspotifyv1.PlayerState) bool {
				item := state.GetItem()
				return item.Id == "" && item.SpotifyUrl == "" && item.Name == "Demo" && item.Artists[0].Name == "Me"
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := fixtureService(t, func(*http.Request) (*http.Response, error) {
				return fixtureResponse(tc.status, tc.body), nil
			})
			res, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{})
			if err != nil || !tc.check(res.GetState()) {
				t.Fatalf("player = %v, %v", res, err)
			}
		})
	}
}

func TestGetPlayerSharesRecentReadsAndForgetsThemAfterCommands(t *testing.T) {
	var reads, commands atomic.Int32
	s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodGet {
			reads.Add(1)
			return fixtureResponse(200, fixturePlayback), nil
		}
		commands.Add(1)
		return fixtureResponse(204, ""), nil
	})
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	first, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(1500 * time.Millisecond)
	second, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{})
	if err != nil || reads.Load() != 1 {
		t.Fatalf("second read = %v, %v after %d requests", second, err, reads.Load())
	}
	if first.State.ProgressMs != 61000 || second.State.ProgressMs != 62500 || !second.State.ObservedAt.AsTime().Equal(now) {
		t.Fatalf("cached progress = %d then %d", first.State.ProgressMs, second.State.ProgressMs)
	}

	if _, err := s.ControlPlayer(t.Context(), &yourspotifyv1.ControlPlayerRequest{
		Command: &yourspotifyv1.ControlPlayerRequest_Pause{Pause: true},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{}); err != nil || reads.Load() != 2 || commands.Load() != 1 {
		t.Fatalf("read after command: %v with %d reads", err, reads.Load())
	}
	now = now.Add(playerCacheTTL)
	if _, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{}); err != nil || reads.Load() != 3 {
		t.Fatalf("expired read: %v with %d reads", err, reads.Load())
	}
}

// However many tabs poll, one user's reads stay at about one per
// playerCacheTTL, and a read is not shared past the end of its track.
func TestGetPlayerReadsAreBoundedPerUser(t *testing.T) {
	var reads atomic.Int32
	s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
		reads.Add(1)
		// 61 of 200 seconds played, so the track ends 139 seconds after a read.
		return fixtureResponse(200, fixturePlayback), nil
	})
	start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	now := start
	s.now = func() time.Time { return now }
	read := func() {
		t.Helper()
		if _, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{}); err != nil {
			t.Fatal(err)
		}
	}

	// Three tabs each read every second for ten minutes.
	for ; now.Before(start.Add(10 * time.Minute)); now = now.Add(time.Second) {
		read()
		read()
		read()
	}
	if got := reads.Load(); got != 20 {
		t.Fatalf("%d reads in ten minutes, want one per %v", got, playerCacheTTL)
	}

	// The cached track ends ten seconds after this read.
	reads.Store(0)
	s = fixtureService(t, func(req *http.Request) (*http.Response, error) {
		reads.Add(1)
		return fixtureResponse(200, strings.Replace(fixturePlayback, `"progress_ms": 61000`, `"progress_ms": 190000`, 1)), nil
	})
	s.now = func() time.Time { return now }
	read()
	now = now.Add(10*time.Second + playerTrackEndSlack - time.Millisecond)
	read()
	if reads.Load() != 1 {
		t.Fatalf("%d reads before the track ended", reads.Load())
	}
	now = now.Add(time.Millisecond)
	read()
	if reads.Load() != 2 {
		t.Fatalf("%d reads after the track ended", reads.Load())
	}
}

// stalePlayback is a reply that stays the same however much time passes,
// as from a device that stalled at the end of a track.
func stalePlayback(progress int) string {
	return strings.Replace(fixturePlayback, `"progress_ms": 61000`, `"progress_ms": `+strconv.Itoa(progress), 1)
}

// Spotify can keep reporting a playing track at or just before its end.
// Tabs that poll every two seconds right before the expected end, window
// focus and three tabs each reading every second must not spend more than
// about one request per playerStallTTL while that lasts.
func TestStalePlaybackAtTrackEndIsReadSparingly(t *testing.T) {
	for _, tc := range []struct {
		name     string
		progress int
		pollsPer time.Duration
		tabs     int
	}{
		{"half a second before the end, one tab every two seconds", 199500, 2 * time.Second, 1},
		{"at the end, one tab every two seconds", 200000, 2 * time.Second, 1},
		{"half a second before the end, three tabs every second", 199500, time.Second, 3},
		{"at the end, three tabs every second", 200000, time.Second, 3},
		{"twenty seconds before the end, one tab every second", 180000, time.Second, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			s := fixtureService(t, func(*http.Request) (*http.Response, error) {
				reads.Add(1)
				return fixtureResponse(200, stalePlayback(tc.progress)), nil
			})
			start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
			now := start
			s.now = func() time.Time { return now }
			poll := func(until time.Time) {
				for ; now.Before(until); now = now.Add(tc.pollsPer) {
					for range tc.tabs {
						if _, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{}); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			poll(start.Add(10 * time.Minute))
			// Reads at 0, 2, 6, 14, 30 and 62 seconds, then once a minute.
			if got := reads.Load(); got > 15 {
				t.Errorf("%d requests in ten minutes", got)
			}
			poll(start.Add(time.Hour))
			if got := reads.Load(); got > 65 {
				t.Errorf("%d requests in an hour", got)
			}
		})
	}
}

// The next track ends the backoff, so ordinary track changes and commands
// are seen promptly.
func TestTrackChangeAndCommandsResetTheStallBackoff(t *testing.T) {
	var reads atomic.Int32
	reply := stalePlayback(199500)
	s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			return fixtureResponse(204, ""), nil
		}
		reads.Add(1)
		return fixtureResponse(200, reply), nil
	})
	start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	now := start
	s.now = func() time.Time { return now }
	read := func() *yourspotifyv1.PlayerState {
		t.Helper()
		res, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return res.State
	}

	// An ordinary transition: the read after the expected end shows the next track.
	read()
	now = now.Add(playerEndMinTTL)
	reply = strings.Replace(fixturePlayback, `"Fixture Song"`, `"Next Song"`, 1)
	if state := read(); state.Item.Name != "Next Song" || reads.Load() != 2 {
		t.Fatalf("read after the end = %v after %d requests", state.Item, reads.Load())
	}

	// A stall backs off, and a command reads Spotify again right away.
	reply = stalePlayback(199500)
	for range 6 {
		now = now.Add(playerStallTTL)
		read()
	}
	before := reads.Load()
	now = now.Add(5 * time.Second)
	read()
	if reads.Load() != before {
		t.Fatalf("stalled state was read again after five seconds")
	}
	if _, err := s.ControlPlayer(t.Context(), &yourspotifyv1.ControlPlayerRequest{
		Command: &yourspotifyv1.ControlPlayerRequest_Next{Next: true},
	}); err != nil {
		t.Fatal(err)
	}
	reply = strings.Replace(fixturePlayback, `"Fixture Song"`, `"Next Song"`, 1)
	if state := read(); state.Item.Name != "Next Song" || reads.Load() != before+1 {
		t.Fatalf("read after the command = %v after %d requests", state.Item, reads.Load())
	}
}

// A short track on repeat starts again from the beginning after each end.
// That is not a stall, so every read after the end shows the new position.
func TestRepeatedShortTrackIsNotAStall(t *testing.T) {
	const track = 20 * time.Second
	start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	now := start
	// The first read sees 19 of 20 seconds played.
	position := func() time.Duration { return (now.Sub(start) + 19*time.Second) % track }
	var reads atomic.Int32
	s := fixtureService(t, func(*http.Request) (*http.Response, error) {
		reads.Add(1)
		body := strings.Replace(stalePlayback(int(position().Milliseconds())), `"duration_ms": 200000`, `"duration_ms": 20000`, 1)
		return fixtureResponse(200, body), nil
	})
	s.now = func() time.Time { return now }
	for ; now.Before(start.Add(10 * time.Minute)); now = now.Add(time.Second) {
		res, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{})
		if err != nil {
			t.Fatal(err)
		}
		shown := time.Duration(res.State.ProgressMs) * time.Millisecond
		if off := (shown - position() + track) % track; off > 3*time.Second && off < track-3*time.Second {
			t.Fatalf("after %v the shared read shows %v of the track instead of %v",
				now.Sub(start), shown, position())
		}
	}
	// About one read after each end of the track and one in between.
	if got := reads.Load(); got > 65 {
		t.Errorf("%d requests in ten minutes", got)
	}
}

// Without repeat, Spotify can still play the same track again from the
// start, for example after Previous in another app.
func TestRestartedShortTrackIsNotAStall(t *testing.T) {
	short := func(progress int) string {
		body := strings.Replace(stalePlayback(progress), `"duration_ms": 200000`, `"duration_ms": 20000`, 1)
		return strings.Replace(body, `"repeat_state": "context"`, `"repeat_state": "off"`, 1)
	}
	reply := short(19000)
	var reads atomic.Int32
	s := fixtureService(t, func(*http.Request) (*http.Response, error) {
		reads.Add(1)
		return fixtureResponse(200, reply), nil
	})
	start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	now := start
	s.now = func() time.Time { return now }
	read := func() *yourspotifyv1.PlayerState {
		t.Helper()
		res, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return res.State
	}
	read()
	now = now.Add(playerEndMinTTL)
	reply = short(1000)
	if state := read(); state.ProgressMs != 1000 || reads.Load() != 2 {
		t.Fatalf("read after the end shows %d ms after %d requests", state.ProgressMs, reads.Load())
	}
	// The restarted track is shared until its own end, not a stall minimum.
	if s.players.entries[fixtureOwner].stalls != 0 {
		t.Fatalf("restart counted as %d stalls", s.players.entries[fixtureOwner].stalls)
	}
}

func TestControlPlayerSendsDocumentedCommands(t *testing.T) {
	for _, tc := range []struct {
		command *yourspotifyv1.ControlPlayerRequest
		want    string
	}{
		{&yourspotifyv1.ControlPlayerRequest{Command: &yourspotifyv1.ControlPlayerRequest_Pause{Pause: true}}, "PUT /v1/me/player/pause"},
		{&yourspotifyv1.ControlPlayerRequest{Command: &yourspotifyv1.ControlPlayerRequest_Resume{Resume: true}}, "PUT /v1/me/player/play"},
		{&yourspotifyv1.ControlPlayerRequest{Command: &yourspotifyv1.ControlPlayerRequest_Next{Next: true}}, "POST /v1/me/player/next"},
		{&yourspotifyv1.ControlPlayerRequest{Command: &yourspotifyv1.ControlPlayerRequest_Previous{Previous: true}}, "POST /v1/me/player/previous"},
		{&yourspotifyv1.ControlPlayerRequest{Command: &yourspotifyv1.ControlPlayerRequest_SeekPositionMs{SeekPositionMs: 90500}}, "PUT /v1/me/player/seek?position_ms=90500"},
		{&yourspotifyv1.ControlPlayerRequest{Command: &yourspotifyv1.ControlPlayerRequest_Shuffle{Shuffle: false}}, "PUT /v1/me/player/shuffle?state=false"},
		{&yourspotifyv1.ControlPlayerRequest{Command: &yourspotifyv1.ControlPlayerRequest_Repeat{Repeat: yourspotifyv1.RepeatMode_REPEAT_MODE_TRACK}}, "PUT /v1/me/player/repeat?state=track"},
		{&yourspotifyv1.ControlPlayerRequest{Command: &yourspotifyv1.ControlPlayerRequest_VolumePercent{VolumePercent: 0}}, "PUT /v1/me/player/volume?volume_percent=0"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			var got []string
			s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
				got = append(got, req.Method+" "+req.URL.RequestURI())
				return fixtureResponse(204, ""), nil
			})
			if _, err := s.ControlPlayer(t.Context(), tc.command); err != nil || !slices.Equal(got, []string{tc.want}) {
				t.Fatalf("requests = %v, %v", got, err)
			}
		})
	}
}

func TestInvalidPlayerCommandsAreUnsent(t *testing.T) {
	s := New(nil, func(context.Context) (string, error) { return fixtureOwner, nil })
	for _, request := range []*yourspotifyv1.ControlPlayerRequest{
		{},
		{Command: &yourspotifyv1.ControlPlayerRequest_VolumePercent{VolumePercent: 101}},
		{Command: &yourspotifyv1.ControlPlayerRequest_Repeat{}},
	} {
		if _, err := s.ControlPlayer(t.Context(), request); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%v: %v", request, err)
		}
	}
	for _, ids := range [][]string{nil, fixtureTracks(maxQueueTracks + 1), {"spotify:track:invalid"}} {
		if _, err := s.QueueTracks(t.Context(), &yourspotifyv1.QueueTracksRequest{TrackIds: ids}); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("queue %d tracks: %v", len(ids), err)
		}
	}
	noSession := New(nil, func(context.Context) (string, error) { return "", nil })
	if _, err := noSession.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{}); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("no session error = %v", err)
	}
}

func TestPlayerFailuresExplainSpotifyReasons(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		read       bool
		want       connect.Code
		message    string
	}{
		{"premium", `{"error":{"status":403,"message":"fixture-secret","reason":"PREMIUM_REQUIRED"}}`, 403, false, connect.CodePermissionDenied, "Premium"},
		{"restricted device", `{"error":{"reason":"DEVICE_NOT_CONTROLLABLE","message":"fixture-secret"}}`, 403, false, connect.CodeFailedPrecondition, "remote control"},
		{"no previous track", `{"error":{"reason":"NO_PREV_TRACK"}}`, 403, false, connect.CodeFailedPrecondition, "does not allow"},
		{"unsafe reason", `{"error":{"reason":"fixture-secret <b>"}}`, 403, false, connect.CodePermissionDenied, "Premium account"},
		{"no device", `{"error":{"reason":"NO_ACTIVE_DEVICE"}}`, 404, false, connect.CodeFailedPrecondition, "start playing"},
		{"missing scope", `{"error":{"status":401,"message":"Permissions missing"}}`, 401, true, connect.CodeUnauthenticated, "Reconnect Spotify"},
		{"denied read", `{"error":{"message":"fixture-secret"}}`, 403, true, connect.CodePermissionDenied, "Reconnect Spotify"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := fixtureService(t, func(*http.Request) (*http.Response, error) {
				return fixtureResponse(tc.status, tc.body), nil
			})
			var err error
			if tc.read {
				_, err = s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{})
			} else {
				_, err = s.ControlPlayer(t.Context(), &yourspotifyv1.ControlPlayerRequest{
					Command: &yourspotifyv1.ControlPlayerRequest_Previous{Previous: true},
				})
			}
			rpcErr, ok := errors.AsType[*connect.Error](err)
			if !ok || rpcErr.Code() != tc.want || !strings.Contains(rpcErr.Message(), tc.message) || strings.Contains(rpcErr.Message(), "fixture-secret") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestPlayerRateLimitIncludesRetryTime(t *testing.T) {
	s := fixtureService(t, func(*http.Request) (*http.Response, error) {
		res := fixtureResponse(429, "")
		res.Header.Set("Retry-After", "7")
		return res, nil
	})
	before := time.Now()
	_, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{})
	rpcErr, ok := errors.AsType[*connect.Error](err)
	if !ok || rpcErr.Code() != connect.CodeResourceExhausted || len(rpcErr.Details()) != 1 {
		t.Fatalf("error = %v", err)
	}
	detail, err := connectproto.UnmarshalErrorDetail(rpcErr.Details()[0])
	retry, ok := detail.(*yourspotifyv1.SpotifyRetryAfter)
	if err != nil || !ok || retry.Until.AsTime().Before(before.Add(6*time.Second)) {
		t.Fatalf("retry detail = %v, %v", detail, err)
	}
}

func TestQueueTracksKeepsOrderAndReportsConfirmedPrefix(t *testing.T) {
	ids := fixtureTracks(3)
	var uris []string
	s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Path != "/v1/me/player/queue" {
			t.Errorf("unexpected request %s %s", req.Method, req.URL)
		}
		uris = append(uris, req.URL.Query().Get("uri"))
		if len(uris) == 3 {
			return fixtureResponse(502, `{"error":{"message":"fixture-secret"}}`), nil
		}
		return fixtureResponse(204, ""), nil
	})
	_, err := s.QueueTracks(t.Context(), &yourspotifyv1.QueueTracksRequest{TrackIds: ids})
	if !slices.Equal(uris, []string{"spotify:track:" + ids[0], "spotify:track:" + ids[1], "spotify:track:" + ids[2]}) {
		t.Fatalf("queued URIs = %v", uris)
	}
	rpcErr, ok := errors.AsType[*connect.Error](err)
	if !ok || rpcErr.Code() != connect.CodeUnavailable || !strings.Contains(rpcErr.Message(), "Spotify confirmed 2 queued tracks.") {
		t.Fatalf("error = %v", err)
	}
	var progress *yourspotifyv1.QueueProgress
	for _, raw := range rpcErr.Details() {
		if detail, err := connectproto.UnmarshalErrorDetail(raw); err == nil {
			if value, ok := detail.(*yourspotifyv1.QueueProgress); ok {
				progress = value
			}
		}
	}
	if progress == nil || progress.QueuedCount != 2 || !progress.OutcomeUncertain {
		t.Fatalf("progress = %v", progress)
	}
}

// Another tab can read the player after a command but before Spotify
// applies it. That stale reply must not be shared with the commanding tab's
// read once Spotify settles, and sharing resumes once the command had time
// to apply.
func TestReadsNearACommandAreNotSharedWhileSpotifyApplies(t *testing.T) {
	var reads atomic.Int32
	var paused atomic.Bool
	s := fixtureService(t, func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			return fixtureResponse(204, ""), nil
		}
		reads.Add(1)
		if paused.Load() {
			return fixtureResponse(200, strings.Replace(fixturePlayback, `"is_playing": true`, `"is_playing": false`, 1)), nil
		}
		return fixtureResponse(200, fixturePlayback), nil
	})
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	read := func() *yourspotifyv1.PlayerState {
		t.Helper()
		res, err := s.GetPlayer(t.Context(), &yourspotifyv1.GetPlayerRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return res.State
	}

	read()
	if _, err := s.ControlPlayer(t.Context(), &yourspotifyv1.ControlPlayerRequest{
		Command: &yourspotifyv1.ControlPlayerRequest_Pause{Pause: true},
	}); err != nil {
		t.Fatal(err)
	}
	// Tab B reads before Spotify applies the pause.
	now = now.Add(100 * time.Millisecond)
	if state := read(); !state.Playing || reads.Load() != 2 {
		t.Fatal("Spotify had not applied the pause yet")
	}
	// Spotify applies the pause, and tab A reads once it settled.
	paused.Store(true)
	now = now.Add(800 * time.Millisecond)
	if state := read(); state.Playing || reads.Load() != 3 {
		t.Fatalf("settled read playing=%v after %d requests", state.Playing, reads.Load())
	}

	// Once the command settled, reads are shared again.
	now = now.Add(playerCommandSettle)
	read()
	now = now.Add(time.Second)
	read()
	if reads.Load() != 4 {
		t.Fatalf("%d requests after the command settled", reads.Load())
	}
}
