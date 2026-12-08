package spotify

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

type ArtistCredit struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Image struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type Album struct {
	ID                   string         `json:"id"`
	Name                 string         `json:"name"`
	Type                 string         `json:"album_type"`
	ReleaseDate          string         `json:"release_date"`
	ReleaseDatePrecision string         `json:"release_date_precision"`
	Artists              []ArtistCredit `json:"artists"`
	Images               []Image        `json:"images"`
}

type Track struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	ISRC        string         `json:"-"`
	DurationMS  int            `json:"duration_ms"`
	DiscNumber  int            `json:"disc_number"`
	TrackNumber int            `json:"track_number"`
	Explicit    bool           `json:"explicit"`
	Artists     []ArtistCredit `json:"artists"`
	Album       Album          `json:"album"`
}

type PlayedTrack struct {
	Track    Track
	PlayedAt time.Time
}

type RecentPage struct {
	Plays          []PlayedTrack
	LatestPlayedAt time.Time // Includes items without a usable catalog track.
}

type recentResponse struct {
	Items []struct {
		PlayedAt string `json:"played_at"`
		Track    struct {
			Track
			Local       bool   `json:"is_local"`
			Type        string `json:"type"`
			ExternalIDs struct {
				ISRC string `json:"isrc"`
			} `json:"external_ids"`
		} `json:"track"`
	} `json:"items"`
}

// RecentlyPlayed requests the complete retained page. Spotify can add old
// plays to this page late, so each request omits an after cursor.
func (c *Client) RecentlyPlayed(ctx context.Context, userID string) (RecentPage, error) {
	var response recentResponse
	err := c.Do(ctx, userID, http.MethodGet, "/me/player/recently-played?limit=50", nil, &response, RequestOptions{Source: SourcePolling})
	if err != nil {
		return RecentPage{}, err
	}
	if response.Items == nil {
		return RecentPage{}, errors.New("Spotify recent history has no items array")
	}
	return recentPageFrom(response), nil
}

func recentPageFrom(response recentResponse) RecentPage {
	page := RecentPage{}
	for _, item := range response.Items {
		playedAt, err := time.Parse(time.RFC3339Nano, item.PlayedAt)
		if err != nil {
			continue
		}
		playedAt = playedAt.UTC()
		if playedAt.After(page.LatestPlayedAt) {
			page.LatestPlayedAt = playedAt
		}
		track := item.Track.Track
		if item.Track.Local || (item.Track.Type != "" && item.Track.Type != "track") ||
			track.ID == "" || track.Album.ID == "" || track.DurationMS < 0 ||
			len(track.Artists) == 0 || track.Artists[0].ID == "" {
			continue
		}
		track.ISRC = NormalizeISRC(item.Track.ExternalIDs.ISRC)
		track.Artists = identifiableCredits(track.Artists)
		track.Album.Artists = identifiableCredits(track.Album.Artists)
		page.Plays = append(page.Plays, PlayedTrack{Track: track, PlayedAt: playedAt})
	}
	return page
}

func identifiableCredits(artists []ArtistCredit) []ArtistCredit {
	var result []ArtistCredit
	for _, artist := range artists {
		if artist.ID != "" {
			result = append(result, artist)
		}
	}
	return result
}

// NormalizeISRC converts Spotify's alternate spellings to the stored form.
func NormalizeISRC(isrc string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToUpper(isrc))
}
