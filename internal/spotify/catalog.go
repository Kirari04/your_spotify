package spotify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"
)

type CatalogIDs struct {
	Tracks  []string
	Artists []string
}

// ErrISRCItem identifies a track endpoint failure eligible for a per-track retry.
// Credential, transport, provider-wide, budget, and rate-limit errors keep
// their own types.
var ErrISRCItem = errors.New("Spotify ISRC item lookup failed")

// Skip the rest of the optional lookups if multiple items fail on one page.
const catalogFailureLimit = 3

type Artist struct {
	ArtistCredit
	Images     []Image          `json:"images,omitempty"`
	Genres     []string         `json:"genres,omitempty"`
	Popularity *int             `json:"popularity,omitempty"`
	Followers  *ArtistFollowers `json:"followers,omitempty"`
}

type ArtistFollowers struct {
	Total int `json:"total"`
}

type trackDetails struct {
	Local       bool   `json:"is_local"`
	Type        string `json:"type"`
	ExternalIDs struct {
		ISRC string `json:"isrc"`
	} `json:"external_ids"`
}

func (t trackDetails) catalogTrack() bool {
	return !t.Local && (t.Type == "" || t.Type == "track")
}

func (c *Client) TrackISRC(ctx context.Context, userID, trackID string) (string, error) {
	return c.trackISRC(ctx, userID, trackID, RequestOptions{Source: SourceCatalog})
}

// LookupISRC uses the shared Spotify queue with the background ISRC budget and pacing.
func (c *Client) LookupISRC(ctx context.Context, userID, trackID string, slowdown time.Duration) (string, error) {
	return c.trackISRC(ctx, userID, trackID, RequestOptions{Source: SourceISRC, Slowdown: slowdown})
}

func (c *Client) trackISRC(ctx context.Context, userID, trackID string, opts RequestOptions) (string, error) {
	var track struct {
		trackDetails
		ID     string `json:"id"`
		Linked struct {
			ID string `json:"id"`
		} `json:"linked_from"`
	}
	found, err := c.catalogItem(ctx, userID, "/tracks/"+url.PathEscape(trackID), &track, opts)
	if !found || err != nil {
		return "", err
	}
	if track.ID == "" || (track.ID != trackID && track.Linked.ID != trackID) {
		err := fmt.Errorf("%w: track lookup returned the wrong ID", errInvalidResponse)
		if opts.Source == SourceISRC {
			err = fmt.Errorf("%w: %w", ErrISRCItem, err)
		}
		return "", err
	}
	if !track.catalogTrack() {
		return "", nil
	}
	return NormalizeISRC(track.ExternalIDs.ISRC), nil
}

func (c *Client) Artist(ctx context.Context, userID, artistID string) (Artist, error) {
	var artist Artist
	found, err := c.catalogItem(ctx, userID, "/artists/"+url.PathEscape(artistID), &artist, RequestOptions{Source: SourceCatalog})
	if !found || err != nil {
		return Artist{}, err
	}
	if artist.ID != artistID || artist.Name == "" {
		return Artist{}, fmt.Errorf("%w: artist lookup returned no matching artist name", errInvalidResponse)
	}
	return artist, nil
}

func (c *Client) catalogItem(ctx context.Context, userID, path string, dst any, opts RequestOptions) (bool, error) {
	access, err := c.requestAccessToken(ctx, userID, opts)
	if err != nil {
		return false, err
	}
	// Only the catalog endpoint can give a definitive answer for this ID.
	_, err = c.do(ctx, access, http.MethodGet, apiBase+path, nil, dst, opts)
	var response *HTTPError
	if errors.As(err, &response) {
		switch response.StatusCode {
		case http.StatusBadRequest, http.StatusNotFound:
			return false, nil
		case http.StatusUnprocessableEntity:
			if opts.Source == SourceISRC {
				err = fmt.Errorf("%w: %w", ErrISRCItem, err)
			}
		}
		return false, err
	}
	if opts.Source == SourceISRC && errors.Is(err, errInvalidResponse) {
		return false, fmt.Errorf("%w: %w", ErrISRCItem, err)
	}
	return err == nil, err
}

// Plan the lookups from the entire page so repeated plays share metadata.
func catalogCandidates(plays []PlayedTrack) (CatalogIDs, map[string]string) {
	var candidates CatalogIDs
	isrcs := make(map[string]string)
	seenArtists := make(map[string]bool)
	for _, play := range plays {
		track := play.Track
		if _, seen := isrcs[track.ID]; !seen {
			candidates.Tracks = append(candidates.Tracks, track.ID)
			isrcs[track.ID] = ""
		}
		if track.ISRC != "" {
			isrcs[track.ID] = track.ISRC
		}
		for _, credits := range [][]ArtistCredit{track.Artists, track.Album.Artists} {
			for _, artist := range credits {
				if !seenArtists[artist.ID] {
					seenArtists[artist.ID] = true
					candidates.Artists = append(candidates.Artists, artist.ID)
				}
			}
		}
	}
	candidates.Tracks = slices.DeleteFunc(candidates.Tracks, func(id string) bool {
		if isrcs[id] != "" {
			return true
		}
		delete(isrcs, id)
		return false
	})
	return candidates, isrcs
}

func (p *Poller) enrichCatalog(ctx context.Context, userID string, plays []PlayedTrack) ([]PlayedTrack, []Artist, error) {
	candidates, isrcs := catalogCandidates(plays)
	missing, err := p.store.MissingCatalog(ctx, candidates)
	if err != nil {
		return nil, nil, fmt.Errorf("check Spotify catalog: %w", err)
	}
	artists := p.lookupCatalog(ctx, userID, missing, isrcs)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	enriched := slices.Clone(plays)
	for i := range enriched {
		track := &enriched[i].Track
		if track.ISRC == "" {
			track.ISRC, track.ISRCChecked = isrcs[track.ID]
		}
	}
	return enriched, artists, nil
}

func (p *Poller) lookupCatalog(ctx context.Context, userID string, missing CatalogIDs, isrcs map[string]string) []Artist {
	failures := 0
	stop := func(err error) bool {
		failures++
		p.logger.Debug("Spotify catalog lookup incomplete", "user", userID, "error", err)
		// A persisted block or exhausted budget also stops enrichment here.
		// The history page can still be saved using the credits it contains.
		var response *HTTPError
		itemFailure := errors.Is(err, errInvalidResponse) || (errors.As(err, &response) && response.StatusCode >= 500)
		return ctx.Err() != nil || failures >= catalogFailureLimit || !itemFailure
	}
	for _, trackID := range missing.Tracks {
		isrc, err := p.client.TrackISRC(ctx, userID, trackID)
		if err != nil {
			if stop(err) {
				return nil
			}
			continue
		}
		isrcs[trackID] = isrc
	}
	artists := make([]Artist, 0, len(missing.Artists))
	for _, artistID := range missing.Artists {
		artist, err := p.client.Artist(ctx, userID, artistID)
		if err != nil {
			if stop(err) {
				break
			}
			continue
		}
		// A definitive miss still records completion, with the name supplied
		// by the simplified credits during ingestion.
		artist.ID = artistID
		artists = append(artists, artist)
	}
	return artists
}
