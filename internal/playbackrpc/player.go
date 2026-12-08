package playbackrpc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// Open tabs and window focus of one user share a recent read instead of
	// each spending a request, so the user's reads stay at about one per
	// playerCacheTTL however many tabs are open. A command or the end of the
	// cached track ends the sharing early.
	playerCacheTTL = 30 * time.Second
	// A read is shared until shortly after the end of its track, so a read
	// right after the end can show the next track.
	playerTrackEndSlack = time.Second
	// A read that expects the track to end is shared for at least this long.
	// When Spotify keeps reporting the same track instead of the next one,
	// for example a stalled device at the end of a track, the minimum
	// doubles with each such read up to playerStallTTL, so a stuck state
	// costs about one request per playerStallTTL.
	playerEndMinTTL = 2 * time.Second
	playerStallTTL  = time.Minute
	// Positions this close count as the same when telling stale replies
	// from playback that repeated, restarted or was sought.
	playerRestartTolerance = time.Second
	// Spotify applies commands eventually, so a read that starts soon after a
	// command can still show the earlier state. Such reads are not shared
	// with later callers.
	playerCommandSettle = 5 * time.Second
	// Each request waits in the shared queue behind other high-priority work.
	playerReadTimeout    = 15 * time.Second
	playerCommandTimeout = 20 * time.Second
	maxQueueTracks       = 20
	coverTargetWidth     = 300
)

type playerCache struct {
	mu      sync.Mutex
	entries map[string]*playerEntry
	// settling holds, per owner, the end of the settle time of the latest command.
	settling map[string]time.Time
}

type playerEntry struct {
	// done is closed after state, err, at and stalls are set.
	done  chan struct{}
	state *yourspotifyv1.PlayerState
	err   error
	at    time.Time
	// settling marks a read that started while a command was settling.
	settling bool
	// stalls counts consecutive reads that still show the same track after its expected end.
	stalls int
}

// read returns a fresh shared read for owner or runs fetch once for all waiting callers.
func (c *playerCache) read(ctx context.Context, owner string, now func() time.Time, fetch func(context.Context) (*yourspotifyv1.PlayerState, error)) (*yourspotifyv1.PlayerState, error) {
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[string]*playerEntry)
	}
	at := now()
	entry := c.entries[owner]
	var previous *playerEntry
	if entry != nil {
		select {
		case <-entry.done:
			if !entry.fresh(at) {
				previous, entry = entry, nil
			}
		default:
		}
	}
	if entry == nil {
		entry = &playerEntry{done: make(chan struct{})}
		if until, ok := c.settling[owner]; ok {
			if at.Before(until) {
				entry.settling = true
			} else {
				delete(c.settling, owner)
			}
		}
		c.entries[owner] = entry
		// A waiting caller can leave without abandoning the read for others.
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), playerReadTimeout)
		go func() {
			defer cancel()
			state, err := fetch(fetchCtx)
			c.mu.Lock()
			entry.state, entry.err, entry.at = state, err, now()
			entry.stalls = stallsAfter(previous, entry)
			close(entry.done)
			c.mu.Unlock()
		}()
	}
	c.mu.Unlock()

	select {
	case <-entry.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if entry.err != nil {
		return nil, entry.err
	}
	return advance(entry.state, now()), nil
}

// expectsEnd reports whether state is shared only until its track ends.
func expectsEnd(state *yourspotifyv1.PlayerState) bool {
	remaining, ok := trackRemaining(state)
	return ok && remaining+playerTrackEndSlack < playerCacheTTL
}

func trackRemaining(state *yourspotifyv1.PlayerState) (time.Duration, bool) {
	if !state.GetPlaying() || state.GetItem().GetDurationMs() == 0 {
		return 0, false
	}
	remaining := int64(state.GetItem().GetDurationMs()) - int64(state.GetProgressMs())
	return time.Duration(max(remaining, 0)) * time.Millisecond, true
}

// stallsAfter counts how often Spotify still reported a track after the end
// that the previous read expected. A read before that end keeps the count.
// A read that shows another track, or the same one at a position playback
// moved to, as when it repeats, restarts or is sought, resets it.
func stallsAfter(previous, next *playerEntry) int {
	if previous == nil || previous.err != nil || next.err != nil ||
		!expectsEnd(previous.state) || !expectsEnd(next.state) || !sameItem(previous.state.Item, next.state.Item) {
		return 0
	}
	elapsed := next.at.Sub(previous.at)
	if moved(previous.state, next.state) {
		return 0
	}
	remaining, _ := trackRemaining(previous.state)
	if elapsed < remaining {
		return previous.stalls
	}
	return previous.stalls + 1
}

// moved reports a reset or meaningful progress short of the track end.
func moved(previous, next *yourspotifyv1.PlayerState) bool {
	tolerance := playerRestartTolerance.Milliseconds()
	duration := int64(next.GetItem().GetDurationMs())
	before, after := int64(previous.GetProgressMs()), int64(next.GetProgressMs())
	return after+tolerance < before || (after > before+tolerance && after+tolerance < duration)
}

func sameItem(a, b *yourspotifyv1.PlayerItem) bool {
	return a.GetKind() == b.GetKind() && a.GetId() == b.GetId() && a.GetName() == b.GetName() &&
		a.GetDurationMs() == b.GetDurationMs()
}

// fresh reports whether a completed read can still be shared at now. A read
// of a playing track expires shortly after the track ends, so the next read
// shows the following track, but no earlier than the stall minimum.
func (e *playerEntry) fresh(now time.Time) bool {
	if e.err != nil || e.settling {
		return false
	}
	return now.Before(e.at.Add(e.shareFor()))
}

func (e *playerEntry) shareFor() time.Duration {
	share := playerCacheTTL
	if remaining, ok := trackRemaining(e.state); ok {
		share = min(share, remaining+playerTrackEndSlack)
		// If a repeat landed at the same early position, sample a different
		// part of the track once before treating further replies as stalled.
		if e.stalls == 1 && e.state.GetRepeat() != yourspotifyv1.RepeatMode_REPEAT_MODE_OFF &&
			e.state.GetProgressMs() < e.state.GetItem().GetDurationMs()/2 {
			share = min(playerCacheTTL, share+playerEndMinTTL)
		}
	}
	minimum := playerStallTTL
	if e.stalls < 8 {
		minimum = min(playerStallTTL, playerEndMinTTL<<e.stalls)
	}
	return max(share, minimum)
}

// forget drops the shared read so the next request sees a command's effect,
// and stops sharing reads until Spotify had time to apply the command.
func (c *playerCache) forget(owner string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// An in-flight read may predate the command, so later callers start a new one.
	delete(c.entries, owner)
	if c.settling == nil {
		c.settling = make(map[string]time.Time)
	}
	c.settling[owner] = now.Add(playerCommandSettle)
}

// advance moves a cached position forward to the time of this response.
func advance(state *yourspotifyv1.PlayerState, now time.Time) *yourspotifyv1.PlayerState {
	if state == nil || !state.Playing || state.ObservedAt == nil {
		return state
	}
	elapsed := now.Sub(state.ObservedAt.AsTime())
	if elapsed <= 0 {
		return state
	}
	next := &yourspotifyv1.PlayerState{
		Device: state.Device, Playing: state.Playing, Item: state.Item, Shuffle: state.Shuffle,
		Repeat: state.Repeat, Disallows: state.Disallows, ObservedAt: timestamppb.New(now),
	}
	progress := uint64(state.ProgressMs) + uint64(elapsed.Milliseconds())
	if duration := uint64(state.GetItem().GetDurationMs()); duration > 0 {
		progress = min(progress, duration)
	}
	next.ProgressMs = uint32(min(progress, uint64(^uint32(0))))
	return next
}

func (s *Service) GetPlayer(ctx context.Context, _ *yourspotifyv1.GetPlayerRequest) (*yourspotifyv1.GetPlayerResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, playerReadTimeout)
	defer cancel()
	state, err := s.players.read(ctx, owner, s.now, func(ctx context.Context) (*yourspotifyv1.PlayerState, error) {
		var playback spotifyPlayback
		opts := spotify.RequestOptions{
			Source: spotify.SourcePlayer, Priority: spotify.PriorityHigh, NoRetry429: true, RedactRateLimitDetails: true,
		}
		dispatched, err := s.client.DoWithDispatch(ctx, owner, http.MethodGet, "/me/player?additional_types=episode", nil, &playback, opts)
		if err != nil {
			return nil, providerError(ctx, readPlayer, err, dispatched, 0)
		}
		return playback.message(s.now()), nil
	})
	if err != nil {
		if _, ok := errors.AsType[*connect.Error](err); !ok {
			err = providerError(ctx, readPlayer, err, false, 0)
		}
		return nil, err
	}
	return &yourspotifyv1.GetPlayerResponse{State: state}, nil
}

func (s *Service) ControlPlayer(ctx context.Context, req *yourspotifyv1.ControlPlayerRequest) (*yourspotifyv1.ControlPlayerResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	method, path, err := playerCommand(req)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, playerCommandTimeout)
	defer cancel()
	dispatched, err := s.client.DoWithDispatch(ctx, owner, method, path, nil, nil, playerWriteOptions())
	if dispatched {
		s.players.forget(owner, s.now())
	}
	if err != nil {
		return nil, providerError(ctx, controlPlayer, err, dispatched, 0)
	}
	return &yourspotifyv1.ControlPlayerResponse{}, nil
}

// playerCommand maps one command to its Spotify endpoint, which applies it to the active device.
func playerCommand(req *yourspotifyv1.ControlPlayerRequest) (method, path string, err error) {
	switch command := req.GetCommand().(type) {
	case *yourspotifyv1.ControlPlayerRequest_Pause:
		return http.MethodPut, "/me/player/pause", nil
	case *yourspotifyv1.ControlPlayerRequest_Resume:
		return http.MethodPut, "/me/player/play", nil
	case *yourspotifyv1.ControlPlayerRequest_Next:
		return http.MethodPost, "/me/player/next", nil
	case *yourspotifyv1.ControlPlayerRequest_Previous:
		return http.MethodPost, "/me/player/previous", nil
	case *yourspotifyv1.ControlPlayerRequest_SeekPositionMs:
		return http.MethodPut, "/me/player/seek?position_ms=" + strconv.FormatUint(uint64(command.SeekPositionMs), 10), nil
	case *yourspotifyv1.ControlPlayerRequest_Shuffle:
		return http.MethodPut, "/me/player/shuffle?state=" + strconv.FormatBool(command.Shuffle), nil
	case *yourspotifyv1.ControlPlayerRequest_Repeat:
		state, ok := map[yourspotifyv1.RepeatMode]string{
			yourspotifyv1.RepeatMode_REPEAT_MODE_OFF:     "off",
			yourspotifyv1.RepeatMode_REPEAT_MODE_CONTEXT: "context",
			yourspotifyv1.RepeatMode_REPEAT_MODE_TRACK:   "track",
		}[command.Repeat]
		if !ok {
			return "", "", connect.NewError(connect.CodeInvalidArgument, "Choose off, context or track repeat.")
		}
		return http.MethodPut, "/me/player/repeat?state=" + state, nil
	case *yourspotifyv1.ControlPlayerRequest_VolumePercent:
		if command.VolumePercent > 100 {
			return "", "", connect.NewError(connect.CodeInvalidArgument, "Volume must be between 0 and 100.")
		}
		return http.MethodPut, "/me/player/volume?volume_percent=" + strconv.FormatUint(uint64(command.VolumePercent), 10), nil
	default:
		return "", "", connect.NewError(connect.CodeInvalidArgument, "Choose a player command.")
	}
}

func (s *Service) QueueTracks(ctx context.Context, req *yourspotifyv1.QueueTracksRequest) (*yourspotifyv1.QueueTracksResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	body, err := trackURIs(req.GetTrackIds(), maxQueueTracks)
	if err != nil {
		return nil, err
	}
	opts := playerWriteOptions()
	confirmed := 0
	for _, uri := range body.URIs {
		path := "/me/player/queue?uri=" + url.QueryEscape(uri)
		dispatched, err := s.client.DoWithDispatch(ctx, owner, http.MethodPost, path, nil, nil, opts)
		if err != nil {
			return nil, providerError(ctx, queueTracks, err, dispatched, confirmed)
		}
		confirmed++
	}
	s.players.forget(owner, s.now())
	return &yourspotifyv1.QueueTracksResponse{QueuedCount: uint32(confirmed)}, nil
}

func playerWriteOptions() spotify.RequestOptions {
	opts := writeOptions()
	opts.Source = spotify.SourcePlayer
	return opts
}

type spotifyImage = spotify.Image

type spotifyPlayback struct {
	Device *struct {
		Name           string `json:"name"`
		Type           string `json:"type"`
		VolumePercent  *int   `json:"volume_percent"`
		SupportsVolume bool   `json:"supports_volume"`
		IsRestricted   bool   `json:"is_restricted"`
	} `json:"device"`
	RepeatState          string          `json:"repeat_state"`
	ShuffleState         bool            `json:"shuffle_state"`
	ProgressMS           *int64          `json:"progress_ms"`
	IsPlaying            bool            `json:"is_playing"`
	Item                 *spotifyItem    `json:"item"`
	CurrentlyPlayingType string          `json:"currently_playing_type"`
	Actions              json.RawMessage `json:"actions"`
}

type spotifyItem struct {
	Type       string                 `json:"type"`
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	DurationMS int64                  `json:"duration_ms"`
	IsLocal    bool                   `json:"is_local"`
	Artists    []spotify.ArtistCredit `json:"artists"`
	Album      *struct {
		ID     string         `json:"id"`
		Name   string         `json:"name"`
		Images []spotifyImage `json:"images"`
	} `json:"album"`
	Images []spotifyImage `json:"images"`
	Show   *struct {
		Name   string         `json:"name"`
		Images []spotifyImage `json:"images"`
	} `json:"show"`
}

// message returns nil when Spotify reports no active device.
func (p spotifyPlayback) message(now time.Time) *yourspotifyv1.PlayerState {
	if p.Device == nil {
		return nil
	}
	state := &yourspotifyv1.PlayerState{
		Device: &yourspotifyv1.PlayerDevice{
			Name: p.Device.Name, Type: p.Device.Type,
			SupportsVolume: p.Device.SupportsVolume, Restricted: p.Device.IsRestricted,
		},
		Playing:    p.IsPlaying,
		ObservedAt: timestamppb.New(now),
		Shuffle:    p.ShuffleState,
		Repeat:     repeatMode(p.RepeatState),
		Disallows:  disallows(p.Actions),
	}
	if volume := p.Device.VolumePercent; volume != nil && *volume >= 0 && *volume <= 100 {
		percent := uint32(*volume)
		state.Device.VolumePercent = &percent
	}
	state.Item = p.item()
	if p.ProgressMS != nil && *p.ProgressMS > 0 {
		progress := uint64(*p.ProgressMS)
		if duration := uint64(state.GetItem().GetDurationMs()); duration > 0 {
			progress = min(progress, duration)
		}
		state.ProgressMs = uint32(min(progress, uint64(^uint32(0))))
	}
	return state
}

func (p spotifyPlayback) item() *yourspotifyv1.PlayerItem {
	if p.CurrentlyPlayingType == "ad" {
		return &yourspotifyv1.PlayerItem{Kind: yourspotifyv1.PlayerItemKind_PLAYER_ITEM_KIND_AD}
	}
	source := p.Item
	if source == nil {
		return nil
	}
	item := &yourspotifyv1.PlayerItem{Name: source.Name}
	if source.DurationMS > 0 {
		item.DurationMs = uint32(min(source.DurationMS, int64(^uint32(0))))
	}
	id := ""
	if !source.IsLocal && spotifyID.MatchString(source.ID) {
		id = source.ID
	}
	switch source.Type {
	case "episode":
		item.Kind = yourspotifyv1.PlayerItemKind_PLAYER_ITEM_KIND_EPISODE
		item.Id = id
		images := source.Images
		if source.Show != nil {
			item.AlbumName = source.Show.Name
			item.Artists = []*yourspotifyv1.ArtistCredit{{Name: source.Show.Name}}
			if len(images) == 0 {
				images = source.Show.Images
			}
		}
		item.CoverUrl = coverURL(images)
		if id != "" {
			item.SpotifyUrl = "https://open.spotify.com/episode/" + id
		}
	default:
		item.Kind = yourspotifyv1.PlayerItemKind_PLAYER_ITEM_KIND_TRACK
		item.Id = id
		for _, artist := range source.Artists {
			credit := &yourspotifyv1.ArtistCredit{Name: artist.Name}
			if spotifyID.MatchString(artist.ID) {
				credit.Id = artist.ID
			}
			item.Artists = append(item.Artists, credit)
		}
		if album := source.Album; album != nil {
			item.AlbumName = album.Name
			if spotifyID.MatchString(album.ID) {
				item.AlbumId = album.ID
			}
			item.CoverUrl = coverURL(album.Images)
		}
		if id != "" {
			item.SpotifyUrl = "https://open.spotify.com/track/" + id
		}
	}
	return item
}

// coverURL picks the smallest HTTPS image that is still sharp at player size.
func coverURL(images []spotifyImage) string {
	best := -1
	for i, image := range images {
		parsed, err := url.Parse(image.URL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			continue
		}
		switch {
		case best < 0:
			best = i
		case image.Width >= coverTargetWidth && (images[best].Width < coverTargetWidth || image.Width < images[best].Width):
			best = i
		case images[best].Width < coverTargetWidth && image.Width > images[best].Width:
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return images[best].URL
}

func repeatMode(state string) yourspotifyv1.RepeatMode {
	switch state {
	case "track":
		return yourspotifyv1.RepeatMode_REPEAT_MODE_TRACK
	case "context":
		return yourspotifyv1.RepeatMode_REPEAT_MODE_CONTEXT
	default:
		return yourspotifyv1.RepeatMode_REPEAT_MODE_OFF
	}
}

// disallows reads actions.disallows, where a true value marks an unavailable command.
func disallows(raw json.RawMessage) *yourspotifyv1.PlayerDisallows {
	var actions struct {
		Disallows map[string]bool `json:"disallows"`
	}
	result := &yourspotifyv1.PlayerDisallows{}
	if len(raw) == 0 || json.Unmarshal(raw, &actions) != nil {
		return result
	}
	d := actions.Disallows
	result.Pausing = d["pausing"]
	result.Resuming = d["resuming"]
	result.Seeking = d["seeking"]
	result.SkippingNext = d["skipping_next"]
	result.SkippingPrev = d["skipping_prev"]
	result.TogglingShuffle = d["toggling_shuffle"]
	result.TogglingRepeatContext = d["toggling_repeat_context"]
	result.TogglingRepeatTrack = d["toggling_repeat_track"]
	return result
}
