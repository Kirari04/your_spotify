package enrichment

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	musicBrainzAPI        = "https://musicbrainz.org/ws/2"
	musicBrainzInterval   = 1100 * time.Millisecond
	musicBrainzTimeout    = 30 * time.Second
	musicBrainzBatch      = 30
	musicBrainzEmptyRetry = 30 * 24 * time.Hour
	maxMusicBrainzGenres  = 6
	maxMusicBrainzBody    = 1 << 20
)

var errMusicBrainzItem = errors.New("MusicBrainz artist lookup failed")

type MusicBrainzClient struct {
	http        *http.Client
	userAgent   string
	interval    time.Duration
	nextRequest time.Time // Owned by the MusicBrainz worker.
}

func NewMusicBrainzClient(client *http.Client, userAgent string) *MusicBrainzClient {
	if client == nil {
		client = http.DefaultClient
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = defaultMusicBrainzUserAgent()
	}
	return &MusicBrainzClient{
		http: client, userAgent: userAgent,
		interval: musicBrainzInterval,
	}
}

func defaultMusicBrainzUserAgent() string {
	version := "dev"
	if info, ok := debug.ReadBuildInfo(); ok {
		if info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		} else {
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" && len(setting.Value) >= 12 {
					version = setting.Value[:12]
					break
				}
			}
		}
	}
	return "YourSpotify/" + version + " (https://github.com/Kirari04/your_spotify)"
}

type musicBrainzGenre struct {
	Name  string
	Count int
}

func (c *MusicBrainzClient) genres(ctx context.Context, spotifyID string) ([]string, error) {
	var links struct {
		Relations []struct {
			Artist *struct{ ID string }
		}
	}
	query := url.Values{
		"resource": {"https://open.spotify.com/artist/" + url.PathEscape(spotifyID)},
		"inc":      {"artist-rels"}, "fmt": {"json"},
	}
	if err := c.get(ctx, "/url?"+query.Encode(), &links); err != nil {
		return nil, err
	}
	for _, relation := range links.Relations {
		if relation.Artist == nil || relation.Artist.ID == "" {
			continue
		}
		var details struct{ Genres []musicBrainzGenre }
		endpoint := "/artist/" + url.PathEscape(relation.Artist.ID) + "?inc=genres&fmt=json"
		if err := c.get(ctx, endpoint, &details); err != nil {
			return nil, err
		}
		return topGenres(details.Genres), nil
	}
	return []string{}, nil
}

func topGenres(genres []musicBrainzGenre) []string {
	slices.SortStableFunc(genres, func(a, b musicBrainzGenre) int {
		// Avoid subtracting counts provided by the remote service.
		switch {
		case a.Count > b.Count:
			return -1
		case a.Count < b.Count:
			return 1
		default:
			return 0
		}
	})
	result := make([]string, 0, min(len(genres), maxMusicBrainzGenres))
	for _, genre := range genres {
		name := strings.ToLower(strings.TrimSpace(genre.Name))
		if genre.Count > 0 && name != "" && !slices.Contains(result, name) {
			result = append(result, name)
			if len(result) == maxMusicBrainzGenres {
				break
			}
		}
	}
	return result
}

type musicBrainzHTTPError struct {
	status     int
	retryAfter time.Time
}

func (e *musicBrainzHTTPError) Error() string {
	return fmt.Sprintf("MusicBrainz returned HTTP %d", e.status)
}

func (c *MusicBrainzClient) get(ctx context.Context, endpoint string, dst any) error {
	if delay := time.Until(c.nextRequest); delay > 0 {
		wait(ctx, delay, nil)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	requestCtx, cancel := context.WithTimeout(ctx, musicBrainzTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, musicBrainzAPI+endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	c.nextRequest = time.Now().Add(c.interval)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		// Read through EOF for ordinary error responses so the transport can
		// reuse the connection. The status is already known if draining fails.
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxMusicBrainzBody+1))
	}
	switch res.StatusCode {
	case http.StatusNotFound, http.StatusBadRequest:
		return nil
	case http.StatusOK:
		payload, err := io.ReadAll(io.LimitReader(res.Body, maxMusicBrainzBody+1))
		if err != nil {
			return err
		}
		if bytes.HasPrefix(bytes.TrimSpace(payload), []byte("<")) {
			return errors.New("MusicBrainz returned a non-JSON page")
		}
		if len(payload) > maxMusicBrainzBody {
			return fmt.Errorf("%w: response exceeds %d bytes", errMusicBrainzItem, maxMusicBrainzBody)
		}
		if err := json.Unmarshal(payload, dst); err != nil {
			return fmt.Errorf("%w: %w", errMusicBrainzItem, err)
		}
		return nil
	default:
		if res.StatusCode == http.StatusUnprocessableEntity {
			return fmt.Errorf("%w: HTTP %d", errMusicBrainzItem, res.StatusCode)
		}
		retry := res.Header.Get("Retry-After")
		until, _ := http.ParseTime(retry)
		if seconds, err := strconv.ParseUint(retry, 10, 32); err == nil {
			until = time.Now().Add(time.Duration(seconds) * time.Second)
		}
		return &musicBrainzHTTPError{status: res.StatusCode, retryAfter: until}
	}
}

func (s *Service) runMusicBrainz(ctx context.Context) {
	for ctx.Err() == nil {
		count, err := s.enrichMusicBrainzBatch(ctx)
		if ctx.Err() != nil {
			return
		}
		delay := idleInterval
		if err != nil {
			s.logger.Warn("MusicBrainz enrichment paused", "error", err)
			if response, ok := err.(*musicBrainzHTTPError); ok {
				delay = max(delay, time.Until(response.retryAfter))
			}
		} else if count == musicBrainzBatch {
			continue
		}
		wait(ctx, delay, nil)
	}
}

func (s *Service) enrichMusicBrainzBatch(ctx context.Context) (int, error) {
	artists, err := s.db.Read().ListMusicBrainzEnrichmentArtists(ctx, storedb.ListMusicBrainzEnrichmentArtistsParams{
		NowMS:     sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true},
		BatchSize: musicBrainzBatch,
	})
	if err != nil {
		return 0, err
	}
	for i, artist := range artists {
		genres, err := s.musicBrainz.genres(ctx, artist.SpotifyID)
		if err != nil {
			if ctx.Err() != nil || !errors.Is(err, errMusicBrainzItem) {
				return i, err
			}
			s.logger.Debug("MusicBrainz artist lookup deferred", "artist", artist.SpotifyID, "error", err)
			genres = []string{}
		}
		payload, err := json.Marshal(genres)
		if err != nil {
			return i, err
		}
		var retryAt time.Time
		if len(genres) == 0 {
			retryAt = time.Now().Add(musicBrainzEmptyRetry)
		}
		err = s.db.Write(ctx, func(tx *storage.Tx) error {
			return tx.PutMusicBrainzEnrichmentGenres(ctx, storedb.PutMusicBrainzEnrichmentGenresParams{
				ArtistID: artist.ID, SpotifyID: artist.SpotifyID, GenresJSON: string(payload),
				NextAttemptAtMS: optionalTime(retryAt),
			})
		})
		if err != nil {
			return i, err
		}
	}
	return len(artists), nil
}

// ArtistGenres returns the artist's Spotify genres when present, with
// MusicBrainz genres as a fallback.
func (s *Service) ArtistGenres(ctx context.Context, artistSpotifyID string) ([]string, error) {
	payload, err := s.db.Read().GetEnrichmentArtistGenres(ctx, artistSpotifyID)
	if err != nil {
		return nil, err
	}
	var genres []string
	err = json.Unmarshal([]byte(payload), &genres)
	return genres, err
}
