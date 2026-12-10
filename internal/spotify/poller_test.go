package spotify

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

type recentFunc func(context.Context, string) (RecentPage, error)

func (fn recentFunc) RecentlyPlayed(ctx context.Context, userID string) (RecentPage, error) {
	return fn(ctx, userID)
}

func (recentFunc) TrackISRC(context.Context, string, string) (string, error) { return "", nil }

func (recentFunc) Artist(context.Context, string, string) (Artist, error) { return Artist{}, nil }

type storedPlay struct {
	listen            Listen
	removed           bool
	artistBlacklisted bool
}

type pollMemory struct {
	accounts       []PollAccount
	tracks         []Track
	artists        []Artist
	plays          []storedPlay
	failAt         int
	trackingChecks int
}

func (m *pollMemory) ListPollAccounts(context.Context) ([]PollAccount, error) {
	return m.accounts, nil
}

func (m *pollMemory) MissingCatalog(_ context.Context, candidates CatalogIDs) (CatalogIDs, error) {
	var missing CatalogIDs
	for _, id := range candidates.Tracks {
		if !slices.ContainsFunc(m.tracks, func(track Track) bool {
			return track.ID == id && (track.ISRC != "" || track.ISRCChecked)
		}) {
			missing.Tracks = append(missing.Tracks, id)
		}
	}
	for _, id := range candidates.Artists {
		if !slices.ContainsFunc(m.artists, func(artist Artist) bool { return artist.ID == id }) {
			missing.Artists = append(missing.Artists, id)
		}
	}
	return missing, nil
}

func (m *pollMemory) WithIngestion(_ context.Context, fn func(IngestionTx) error) error {
	tx := *m
	tx.tracks = slices.Clone(m.tracks)
	tx.artists = slices.Clone(m.artists)
	tx.plays = slices.Clone(m.plays)
	if err := fn(&tx); err != nil {
		return err
	}
	m.tracks, m.artists, m.plays = tx.tracks, tx.artists, tx.plays
	m.trackingChecks = tx.trackingChecks
	return nil
}

func (m *pollMemory) UpsertArtist(_ context.Context, artist Artist) error {
	m.artists = append(m.artists, artist)
	return nil
}

func (m *pollMemory) UpsertTrack(_ context.Context, track Track) (string, error) {
	m.tracks = append(m.tracks, track)
	if track.ID == "edition" {
		return "canonical", nil
	}
	return "", nil
}

func (m *pollMemory) HasListen(_ context.Context, userID string, trackIDs []string, after, before time.Time) (bool, error) {
	for _, stored := range m.plays {
		l := stored.listen
		if l.UserID == userID && slices.Contains(trackIDs, l.TrackID) && l.PlayedAt.After(after) && l.PlayedAt.Before(before) {
			return true, nil
		}
	}
	return false, nil
}

func (m *pollMemory) InsertListen(_ context.Context, listen Listen) error {
	if m.failAt > 0 && len(m.plays)+1 == m.failAt {
		return errors.New("injected insert failure")
	}
	m.plays = append(m.plays, storedPlay{listen: listen})
	return nil
}

func (m *pollMemory) RecordTrackingCheck(context.Context, string, time.Time, time.Time) error {
	m.trackingChecks++
	return nil
}

func TestPollerUsesOriginalCreditsAndMatchesRemovedOrBlacklistedPlays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &requestMemory{}
		q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case apiBase + "/tracks/edition":
				return jsonResponse(200, `{"id":"linked-edition","linked_from":{"id":"edition"},"external_ids":{"isrc":"gb-a1b-19-12345"}}`), nil
			case apiBase + "/artists/primary":
				return jsonResponse(200, `{"id":"primary","name":"Primary","images":[{"url":"https://example.test/artist.png"}],"genres":["folk"],"followers":{"total":42}}`), nil
			case apiBase + "/me/player/recently-played?limit=50":
			default:
				t.Errorf("unexpected catalog URL: %s", req.URL)
			}
			const track = `{
				"id":"edition","name":"Track","duration_ms":12345,
				"artists":[{"id":"primary","name":"Primary"},{"id":"guest","name":"Guest"}],
				"album":{"id":"original-album","name":"Edition","images":[{"url":"https://example.test/cover.png"}]}
			}`
			return jsonResponse(200, `{"items":[
				{"played_at":"2000-01-01T04:30:00Z","track":{"is_local":true}},
				{"played_at":"1999-12-31T23:59:30Z","track":`+track+`},
				{"played_at":"2000-01-01T01:40:00.123+02:00","track":`+track+`},
				{"played_at":"1999-12-31T23:40:10.123Z","track":`+track+`},
				{"played_at":"1999-12-31T23:20:00Z","track":`+track+`}
			]}`), nil
		}, 0)
		credentials := &credentialMemory{credentials: Credentials{AccessToken: "live", ExpiresAt: time.Now().Add(time.Hour)}}
		client := testClient(q, credentials)
		poll := &pollMemory{accounts: []PollAccount{{UserID: "user"}}, artists: []Artist{{ArtistCredit: ArtistCredit{ID: "guest"}}}, plays: []storedPlay{
			{listen: Listen{UserID: "user", TrackID: "edition", PlayedAt: parseTime(t, "1999-12-31T23:59:29Z")}, removed: true},
			{listen: Listen{UserID: "user", TrackID: "canonical", PlayedAt: parseTime(t, "1999-12-31T23:20:29Z")}, artistBlacklisted: true},
			{listen: Listen{UserID: "user", TrackID: "canonical", PlayedAt: parseTime(t, "1999-12-31T23:39:30.123Z")}},
			{listen: Listen{UserID: "another-user", TrackID: "canonical", PlayedAt: parseTime(t, "1999-12-31T23:40:00.123Z")}},
		}}
		poller := NewPoller(client, poll, false, slog.New(slog.DiscardHandler))
		if err := poller.pollOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(poll.tracks) != 1 || poll.tracks[0].ISRC != "GBA1B1912345" || len(poll.tracks[0].Album.Images) != 1 {
			t.Fatalf("embedded catalog = %+v", poll.tracks)
		}
		if len(poll.artists) != 2 {
			t.Fatalf("got %d artists, want one stored and one fetched", len(poll.artists))
		}
		artist := poll.artists[1]
		if artist.ID != "primary" || len(artist.Images) != 1 || !slices.Equal(artist.Genres, []string{"folk"}) ||
			artist.Followers == nil || artist.Followers.Total != 42 {
			t.Fatalf("fetched artist = %+v", artist)
		}
		if len(poll.plays) != 6 {
			t.Fatalf("got %d plays, want 4 stored and 2 new", len(poll.plays))
		}
		for i, value := range []string{"1999-12-31T23:40:00.123Z", "1999-12-31T23:40:10.123Z"} {
			l := poll.plays[4+i].listen
			if l.UserID != "user" || l.TrackID != "canonical" || l.OriginalTrackID != "edition" || l.AlbumID != "original-album" ||
				l.PrimaryArtistID != "primary" || !slices.Equal(l.ArtistIDs, []string{"primary", "guest"}) ||
				l.DurationMS != 12345 || l.PlayedAt.Format(time.RFC3339Nano) != value || l.PlayedAt.Location() != time.UTC {
				t.Fatalf("play = %+v, want canonical identity and original playback facts", l)
			}
		}
		if err := poller.pollOnce(t.Context()); err != nil || len(poll.plays) != 6 || len(store.events) != 4 {
			t.Fatalf("overlapping poll: %d plays, %d fetches, error %v", len(poll.plays), len(store.events), err)
		}
		for i, source := range []Source{SourcePolling, SourceCatalog, SourceCatalog, SourcePolling} {
			if store.events[i].Source != source {
				t.Fatalf("request %d recorded as %q, want %q", i, store.events[i].Source, source)
			}
		}
	})
}

func TestPollerRollsBackOnInsertFailure(t *testing.T) {
	memory := &pollMemory{failAt: 2}
	poller := NewPoller(recentFunc(nil), memory, false, slog.New(slog.DiscardHandler))
	track := Track{ID: "track", Album: Album{ID: "album"}, Artists: []ArtistCredit{{ID: "artist"}}}
	plays := []PlayedTrack{{Track: track, PlayedAt: time.Now()}, {Track: track, PlayedAt: time.Now().Add(-time.Minute)}}
	if err := poller.ingest(t.Context(), "user", plays, time.Now()); err == nil || len(memory.tracks) != 0 || len(memory.plays) != 0 {
		t.Fatalf("failed ingest returned %v after storing %d tracks and %d listens", err, len(memory.tracks), len(memory.plays))
	}
	if memory.trackingChecks != 0 {
		t.Fatal("failed ingest recorded a successful tracking check")
	}
	memory.failAt = 0
	if err := poller.ingest(t.Context(), "user", plays, time.Now()); err != nil || len(memory.plays) != 2 {
		t.Fatalf("retry stored %d listens and returned %v", len(memory.plays), err)
	}
}

func TestPollerCatalogLookupErrors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		definitive bool
	}{
		{"bad request", http.StatusBadRequest, "{}", true},
		{"not found", http.StatusNotFound, "{}", true},
		{"unauthorized", http.StatusUnauthorized, "{}", false},
		{"forbidden", http.StatusForbidden, "{}", false},
		{"unavailable", http.StatusServiceUnavailable, "{}", false},
		{"invalid JSON", http.StatusOK, "{", false},
		{"missing artist", http.StatusOK, "{}", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				q := testQueue(t, &requestMemory{}, func(req *http.Request) (*http.Response, error) {
					switch req.URL.Path {
					case "/v1/tracks/track":
						return jsonResponse(200, `{"id":"track","external_ids":{"isrc":"gb-a1b-19-12345"}}`), nil
					case "/v1/artists/artist":
						return jsonResponse(200, `{"id":"artist","name":"Artist"}`), nil
					case "/v1/artists/album-artist":
						return jsonResponse(tt.status, tt.body), nil
					default:
						return nil, errors.New("unexpected catalog request")
					}
				}, DefaultMinDelay)
				credentials := &credentialMemory{credentials: Credentials{AccessToken: "live", ExpiresAt: time.Now().Add(time.Hour)}}
				memory := &pollMemory{}
				poller := NewPoller(testClient(q, credentials), memory, false, slog.New(slog.DiscardHandler))
				plays := []PlayedTrack{{
					Track: Track{
						ID:      "track",
						Album:   Album{ID: "album", Artists: []ArtistCredit{{ID: "album-artist"}}},
						Artists: []ArtistCredit{{ID: "artist"}},
					},
					PlayedAt: time.Now(),
				}}
				err := poller.ingest(t.Context(), "user", plays, time.Now())
				wantArtists := 1
				if tt.definitive {
					wantArtists++
				}
				if err != nil || len(memory.artists) != wantArtists || len(memory.tracks) != 1 ||
					memory.tracks[0].ISRC != "GBA1B1912345" || len(memory.plays) != 1 {
					t.Fatalf("enrichment returned %v and stored %d artists, %d tracks, %d plays",
						err, len(memory.artists), len(memory.tracks), len(memory.plays))
				}
			})
		})
	}
}

const recentTrack = `{"items":[{
	"played_at":"1999-12-31T23:59:30Z",
	"track":{"id":"track","duration_ms":1000,"artists":[{"id":"artist","name":"Simplified"}],"album":{"id":"album"}}
}]}`

func TestPollerPreservesHistoryWhenCatalogCreatesBlock(t *testing.T) {
	for _, cancelDuringLookup := range []bool{false, true} {
		name := "commit fetched page"
		if cancelDuringLookup {
			name = "respect shutdown cancellation"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				requests := &requestMemory{}
				transport := func(req *http.Request) (*http.Response, error) {
					switch req.URL.Path {
					case "/v1/me/player/recently-played":
						return jsonResponse(200, recentTrack), nil
					case "/v1/tracks/track":
						if cancelDuringLookup {
							cancel()
						}
						res := jsonResponse(429, "{}")
						res.Header.Set("Retry-After", "3600")
						return res, nil
					default:
						t.Errorf("unexpected request: %s", req.URL.Path)
						return nil, errors.New("unexpected request")
					}
				}
				q := testQueue(t, requests, transport, 0)
				credentials := &credentialMemory{credentials: Credentials{AccessToken: "live", ExpiresAt: time.Now().Add(time.Hour)}}
				client := testClient(q, credentials)
				memory := &pollMemory{accounts: []PollAccount{{UserID: "user"}, {UserID: "another-user"}}}
				poller := NewPoller(client, memory, false, slog.New(slog.DiscardHandler))
				err := poller.pollOnce(ctx)
				if cancelDuringLookup {
					if !errors.Is(err, context.Canceled) || len(memory.plays) != 0 {
						t.Fatalf("canceled poll returned %v and saved %d plays", err, len(memory.plays))
					}
				} else if err != nil || len(memory.plays) != 1 || len(memory.tracks) != 1 ||
					memory.tracks[0].ISRCChecked || !slices.Equal(memory.tracks[0].Artists, []ArtistCredit{{ID: "artist", Name: "Simplified"}}) {
					t.Fatalf("blocked catalog returned %v and saved %d plays with tracks %+v", err, len(memory.plays), memory.tracks)
				}
				if err := client.Drain(t.Context()); err != nil {
					t.Fatal(err)
				}
				restored := testClient(testQueue(t, requests, transport, 0), credentials)
				_, err = restored.RecentlyPlayed(t.Context(), "another-user")
				var limit *RateLimitedError
				if !errors.As(err, &limit) || limit.Kind != OutcomeBan || len(requests.events) != 2 {
					t.Fatalf("restored block returned %v with %d attempts", err, len(requests.events))
				}
			})
		})
	}
}

func TestPollerCatalogObeysBudgetWhenRetryingIncompleteTracks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		requests := &requestMemory{limits: BudgetLimits{Daily: 2}}
		q := testQueue(t, requests, func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/v1/me/player/recently-played":
				return jsonResponse(200, recentTrack), nil
			case "/v1/tracks/track":
				return jsonResponse(503, "{}"), nil
			default:
				t.Errorf("unexpected request: %s", req.URL.Path)
				return nil, errors.New("unexpected request")
			}
		}, 0)
		credentials := &credentialMemory{credentials: Credentials{AccessToken: "live", ExpiresAt: time.Now().Add(time.Hour)}}
		client := testClient(q, credentials)
		memory := &pollMemory{accounts: []PollAccount{{UserID: "user"}}}
		poller := NewPoller(client, memory, false, slog.New(slog.DiscardHandler))
		for range 2 {
			if err := poller.pollOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if len(memory.plays) != 1 || len(requests.events) != 3 || requests.events[1].Source != SourceCatalog ||
			requests.events[2].Source != SourcePolling {
			t.Fatalf("budget-limited enrichment stored %d plays with events %+v", len(memory.plays), requests.events)
		}
	})
}

func TestPollerActiveAndIdleCadenceAndDisable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		times := make(map[string][]time.Duration)
		client := recentFunc(func(_ context.Context, userID string) (RecentPage, error) {
			times[userID] = append(times[userID], time.Since(start))
			if time.Since(start) >= 10*time.Minute {
				cancel()
			}
			if userID == "active" {
				return RecentPage{LatestPlayedAt: time.Now()}, nil
			}
			return RecentPage{}, nil
		})
		memory := &pollMemory{accounts: []PollAccount{
			{UserID: "idle"}, {UserID: "active"}, {UserID: "reauth", ReauthRequired: true},
		}}
		logger := slog.New(slog.DiscardHandler)
		if err := NewPoller(client, memory, true, logger).Run(ctx); err != nil || len(times) != 0 {
			t.Fatalf("disabled poller: %v, attempts %v", err, times)
		}
		if err := NewPoller(client, memory, false, logger).Run(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("poller stop: %v", err)
		}
		wantActive := []time.Duration{0, 2 * time.Minute, 4 * time.Minute, 6 * time.Minute, 8 * time.Minute}
		wantIdle := []time.Duration{0, 10 * time.Minute}
		if !slices.Equal(times["active"], wantActive) || !slices.Equal(times["idle"], wantIdle) || len(times["reauth"]) != 0 {
			t.Fatalf("poll attempts = %v", times)
		}
		// All polls but the canceled final attempt completed with an empty list.
		if memory.trackingChecks != len(wantActive)+len(wantIdle)-1 {
			t.Fatalf("recorded %d successful tracking checks", memory.trackingChecks)
		}
	})
}

func TestPollerRetriesTransientErrorsOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hits := 0
		logger := slog.New(slog.DiscardHandler)
		client := recentFunc(func(context.Context, string) (RecentPage, error) {
			hits++
			switch hits {
			case 1:
				return RecentPage{}, io.ErrUnexpectedEOF
			case 2:
				return RecentPage{}, &HTTPError{StatusCode: 503}
			default:
				return RecentPage{}, &RateLimitedError{Until: time.Now().Add(time.Hour), Kind: OutcomeBan}
			}
		})
		poller := NewPoller(client, &pollMemory{}, false, logger)
		start := time.Now()
		_, err := poller.fetch(t.Context(), "user")
		var limited *RateLimitedError
		if !errors.As(err, &limited) || hits != 3 || time.Since(start) != time.Minute {
			t.Fatalf("retry returned %v after %d attempts over %v", err, hits, time.Since(start))
		}
	})
}

func TestPollerDoesNotRetryMalformedRecentHistory(t *testing.T) {
	for _, body := range []string{`{}`, `{"items":null}`, `{"items":{}}`, `{"items":[`} {
		t.Run(body, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				store := &requestMemory{}
				q := testQueue(t, store, func(*http.Request) (*http.Response, error) {
					return jsonResponse(200, body), nil
				}, DefaultMinDelay)
				credentials := &credentialMemory{credentials: Credentials{AccessToken: "live", ExpiresAt: start.Add(time.Hour)}}
				poller := NewPoller(testClient(q, credentials), &pollMemory{}, false, slog.New(slog.DiscardHandler))
				_, err := poller.fetch(t.Context(), "user")
				if !errors.Is(err, errInvalidResponse) || len(store.events) != 1 || time.Since(start) != 0 {
					t.Fatalf("invalid history returned %v after %d requests over %v", err, len(store.events), time.Since(start))
				}
			})
		})
	}
}

func parseTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
