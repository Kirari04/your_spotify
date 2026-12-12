package importservice

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
)

var errSpotifyRequest = errors.New("Spotify rejected the history import request or returned invalid data")

type resolver struct {
	client  *spotify.Client
	store   Store
	load    LoadStagedCatalog
	catalog *spotifydb.Store
}

type trackResponse struct {
	spotify.Track
	Local       bool   `json:"is_local"`
	Type        string `json:"type"`
	ExternalIDs struct {
		ISRC string `json:"isrc"`
	} `json:"external_ids"`
	LinkedFrom struct {
		ID string `json:"id"`
	} `json:"linked_from"`
}

func (r resolver) Resolve(ctx context.Context, job historyimport.Job, key historyimport.Lookup) (*historyimport.Track, error) {
	var response trackResponse
	if key.ID != "" {
		local, err := r.store.LookupCatalogTrack(ctx, key.ID)
		if err != nil || local != nil {
			return local, err
		}
		if !validID(key.ID) {
			return nil, nil
		}
		staged, _, err := r.load(ctx, job, key.ID)
		if err != nil {
			return nil, err
		}
		if staged.ID != "" {
			return importedTrack(staged), nil
		}
		found, err := r.get(ctx, job, "/tracks/"+url.PathEscape(key.ID), &response, true)
		if err != nil || !found {
			return nil, err
		}
		if response.ID != key.ID && response.LinkedFrom.ID != key.ID {
			return nil, errSpotifyRequest
		}
	} else {
		title, artist := key.SearchTerms()
		title, artist = searchTerm(title), searchTerm(artist)
		if title == "" || artist == "" {
			return nil, nil
		}
		query := url.Values{
			"q": {"track:" + title + " artist:" + artist}, "type": {"track"}, "limit": {"10"},
		}
		var search struct {
			Tracks struct {
				Items []trackResponse `json:"items"`
			} `json:"tracks"`
		}
		found, err := r.get(ctx, job, "/search?"+query.Encode(), &search, false)
		if err != nil || !found {
			return nil, err
		}
		if search.Tracks.Items == nil {
			return nil, errSpotifyRequest
		}
		if len(search.Tracks.Items) == 0 {
			return nil, nil
		}
		response, found = matchSearch(key, search.Tracks.Items)
		if !found {
			return nil, historyimport.ErrSearchMismatch
		}
	}
	if response.Local || (response.Type != "" && response.Type != "track") {
		return nil, nil
	}
	track := response.Track
	if !validID(track.ID) || !validID(track.Album.ID) ||
		len(track.Artists) == 0 || !validID(track.Artists[0].ID) ||
		track.DurationMS < 0 || int64(track.DurationMS) > math.MaxUint32 {
		return nil, errSpotifyRequest
	}
	track.ISRC = spotify.NormalizeISRC(response.ExternalIDs.ISRC)
	track.ISRCChecked = true

	staged, artists, err := r.load(ctx, job, track.ID)
	if err != nil {
		return nil, err
	}
	if staged.ID == "" {
		if err := r.store.StageCatalog(ctx, job, track, artists); err != nil {
			return nil, err
		}
	} else {
		// The engine caches lookups independently of Spotify track IDs.
		// Reuse the release snapshot shared by aliases and search results.
		track = staged
	}
	return importedTrack(track), nil
}

// Basic exports lack a track ID. Keep version qualifiers and compare with
// the original export even when Spotify needed a shortened search query.
func matchSearch(key historyimport.Lookup, items []trackResponse) (trackResponse, bool) {
	normalize := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	title, artist := normalize(key.Title), normalize(key.Artist)
	var best trackResponse
	bestScore := 0
	ambiguous := false
	for _, item := range items {
		if item.Local || (item.Type != "" && item.Type != "track") || !strings.EqualFold(normalize(item.Name), title) {
			continue
		}
		score := 0
		for i, credit := range item.Artists {
			if strings.EqualFold(normalize(credit.Name), artist) {
				score = 1
				if i == 0 {
					score = 2
				}
				break
			}
		}
		if score == 0 || score < bestScore {
			continue
		}
		if score > bestScore {
			best, bestScore, ambiguous = item, score, false
			continue
		}
		// Different releases can still identify the same recording.
		isrc := spotify.NormalizeISRC(best.ExternalIDs.ISRC)
		if item.ID != best.ID && (isrc == "" || isrc != spotify.NormalizeISRC(item.ExternalIDs.ISRC)) {
			ambiguous = true
		}
	}
	return best, bestScore > 0 && !ambiguous
}

func importedTrack(track spotify.Track) *historyimport.Track {
	converted := &historyimport.Track{
		ID: track.ID, Name: track.Name, AlbumID: track.Album.ID,
		ISRC: track.ISRC, DurationMS: int64(track.DurationMS),
	}
	for _, artist := range track.Artists {
		if validID(artist.ID) {
			converted.ArtistIDs = append(converted.ArtistIDs, artist.ID)
		}
	}
	return converted
}

func (r resolver) Prepare(ctx context.Context, job historyimport.Job, resolved historyimport.Track) error {
	track, artists, err := r.load(ctx, job, resolved.ID)
	if err != nil || track.ID == "" {
		return err // A locally reused release has no staged data to enrich.
	}
	seen := make(map[string]bool, len(artists))
	for _, artist := range artists {
		seen[artist.ID] = true
	}

	var candidates spotify.CatalogIDs
	names := make(map[string]string)
	for _, credits := range [][]spotify.ArtistCredit{track.Artists, track.Album.Artists} {
		for _, credit := range credits {
			if !validID(credit.ID) || seen[credit.ID] {
				continue
			}
			candidates.Artists = append(candidates.Artists, credit.ID)
			names[credit.ID] = credit.Name
			seen[credit.ID] = true
		}
	}
	missing, err := r.catalog.MissingCatalog(ctx, candidates)
	if err != nil {
		return err
	}
	for _, id := range missing.Artists {
		var artist spotify.Artist
		found, err := r.get(ctx, job, "/artists/"+url.PathEscape(id), &artist, true)
		if err != nil {
			return err
		}
		if !found {
			artist.ArtistCredit = spotify.ArtistCredit{ID: id, Name: names[id]}
		} else if artist.ID != id || artist.Name == "" {
			return errSpotifyRequest
		}
		artists = append(artists, artist)
		if err := r.store.StageCatalog(ctx, job, track, artists); err != nil {
			return err
		}
	}
	return nil
}

func (r resolver) get(ctx context.Context, job historyimport.Job, path string, dst any, allowBadID bool) (bool, error) {
	err := r.client.Do(ctx, job.UserID, http.MethodGet, path, nil, dst, spotify.RequestOptions{Source: spotify.SourceImport})
	var response *spotify.HTTPError
	if errors.As(err, &response) {
		switch {
		case allowBadID && (response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusBadRequest):
			return false, nil
		case !allowBadID && response.StatusCode == http.StatusBadRequest:
			// A rejected query can use the engine's alternate Privacy
			// terms. An HTTP error alone is never a cached search miss.
			return false, historyimport.ErrSearchRejected
		}
	}
	return err == nil, spotifyError(err)
}

func spotifyError(err error) error {
	var response *spotify.HTTPError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, spotify.ErrReauthRequired),
		errors.As(err, &response) && response.StatusCode == http.StatusUnauthorized:
		return &historyimport.Pause{Reason: historyimport.ReauthRequired}
	}
	if limited, ok := errors.AsType[*spotify.RateLimitedError](err); ok {
		return &historyimport.Pause{Reason: historyimport.RateLimited, Until: limited.Until}
	}
	if budget, ok := errors.AsType[*spotify.BudgetExceededError](err); ok {
		return &historyimport.Pause{Reason: historyimport.BudgetExceeded, Until: budget.Until, Cause: budget}
	}
	if errors.As(err, &response) && response.StatusCode < 500 && response.StatusCode != http.StatusRequestTimeout {
		return errSpotifyRequest
	}
	// Drop underlying transport and decode errors, which may contain URLs or
	// response data. The scheduler only needs their retry category.
	return historyimport.ErrTemporary
}

func searchTerm(value string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, value))
}

func validID(id string) bool {
	return id != "" && strings.IndexFunc(id, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) < 0
}
