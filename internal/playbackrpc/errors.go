package playbackrpc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/spotify"
)

type operation int

const (
	playTracks operation = iota
	listPlaylists
	createPlaylist
	appendTracks
)

func providerError(action operation, err error, confirmed int) *connect.Error {
	code, message, uncertain := failure(action, err)
	switch action {
	case createPlaylist:
		if uncertain {
			message += " Check your Spotify library for the playlist before creating it again."
		}
	case appendTracks:
		if confirmed > 0 {
			message = fmt.Sprintf("Spotify confirmed %d track additions. %s", confirmed, message)
		}
		if uncertain {
			message += " Check the playlist in Spotify before adding more tracks."
		}
		detail, detailErr := connectproto.NewErrorDetail(&yourspotifyv1.PlaylistAppendProgress{
			AddedCount: uint32(confirmed), OutcomeUncertain: uncertain,
		})
		if detailErr == nil {
			return connect.NewError(code, message).WithDetail(detail)
		}
	}
	return connect.NewError(code, message)
}

// failure uses the provider status only. Provider bodies and transport errors
// can contain sensitive data and never become RPC messages.
func failure(action operation, err error) (code connect.Code, message string, uncertain bool) {
	limited, rateLimited := errors.AsType[*spotify.RateLimitedError](err)
	upstream, hasStatus := errors.AsType[*spotify.HTTPError](err)
	switch {
	case rateLimited:
		return connect.CodeResourceExhausted, "Spotify is rate limiting requests. Try again after " + limited.Until.UTC().Format(time.RFC3339) + ".", false
	case errors.Is(err, spotify.ErrReauthRequired) || hasStatus && upstream.StatusCode == http.StatusUnauthorized:
		return connect.CodeUnauthenticated, "Reconnect your Spotify account to continue.", false
	case errors.Is(err, context.Canceled):
		return connect.CodeCanceled, "The Spotify request was canceled.", true
	case errors.Is(err, context.DeadlineExceeded):
		return connect.CodeDeadlineExceeded, "The Spotify request timed out.", true
	case hasStatus:
		switch upstream.StatusCode {
		case http.StatusForbidden:
			switch action {
			case playTracks:
				return connect.CodePermissionDenied, "Spotify blocked playback. Use a Premium account and an active device, or reconnect Spotify to grant playback access.", false
			case appendTracks:
				return connect.CodePermissionDenied, "Spotify denied playlist access. Choose a playlist you can edit, or reconnect Spotify to grant playlist access.", false
			case listPlaylists, createPlaylist:
				return connect.CodePermissionDenied, "Spotify denied playlist access. Reconnect Spotify to grant playlist permissions and check that this account can use the Spotify app.", false
			}
		case http.StatusNotFound:
			if action == playTracks {
				return connect.CodeFailedPrecondition, "Open Spotify and start playing on a device, then try again.", false
			}
			if action == appendTracks {
				return connect.CodeNotFound, "Spotify could not find that playlist. Reload your playlists and choose an available one.", false
			}
		case http.StatusBadRequest, http.StatusUnprocessableEntity:
			return connect.CodeInvalidArgument, "Spotify rejected the request. Check the selected tracks or playlist details.", false
		}
	}
	return connect.CodeUnavailable, "Spotify could not confirm the request.", true
}
