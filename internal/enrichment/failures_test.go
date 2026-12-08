package enrichment

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func TestISRCItemFailuresRetryDurablyWithoutBlockingLaterTracks(t *testing.T) {
	db, user := testStore(t)
	ctx := t.Context()
	for _, id := range []string{"malformed", "wrong-link", "gone", "relinked"} {
		addTrack(t, db, id, "", "{}")
	}
	var calls []string
	client, queue := newISRCFixtureClient(t, db, user, func(req *http.Request) (*http.Response, error) {
		id := strings.TrimPrefix(req.URL.Path, "/v1/tracks/")
		calls = append(calls, id)
		switch id {
		case "malformed":
			return response(http.StatusOK, `{"id":`), nil
		case "wrong-link":
			return response(http.StatusOK, `{"id":"other","linked_from":{"id":"unrelated"},"external_ids":{"isrc":"BAD"}}`), nil
		case "gone":
			return response(http.StatusNotFound, `{}`), nil
		case "relinked":
			return response(http.StatusOK, `{"id":"market-version","linked_from":{"id":"relinked"},"external_ids":{"isrc":"US-XXX-1234567"}}`), nil
		default:
			return nil, fmt.Errorf("unexpected Spotify request %s", req.URL.Path)
		}
	})
	s := New(db, client, nil, nil, nil)
	must(t, s.StartISRC(ctx, "admin"))
	job, err := db.Read().GetISRCEnrichmentJob(ctx)
	must(t, err)
	must(t, s.recordLookupState(ctx, job, "running", time.Time{}, 0))

	for attempt := int64(1); attempt <= lookupQuickAttempts; attempt++ {
		s = New(db, client, nil, nil, nil)
		_, err := s.stepISRC(ctx)
		must(t, err)
		must(t, queue.Drain(ctx))
		status, err := s.ISRCStatus(ctx)
		must(t, err)
		if status.LookupState != "running" || status.Found != 1 || status.None != 1 ||
			status.Checked != 2 || status.Remaining != 2 {
			t.Fatalf("attempt %d: unexpected status %+v", attempt, status)
		}
		before := len(calls)
		delay, err := s.stepISRC(ctx)
		must(t, err)
		if delay <= 0 || len(calls) != before {
			t.Fatalf("retried a track before it was due: %v", calls[before:])
		}
		pending, err := db.Read().ListISRCEnrichmentUncheckedTracks(ctx, storedb.ListISRCEnrichmentUncheckedTracksParams{
			NowMS: optionalTime(time.Now().Add(2 * lookupItemRetry)), BatchSize: lookupBatch,
		})
		must(t, err)
		if attempt == lookupQuickAttempts {
			if len(pending) != 0 {
				t.Fatalf("tracks remained eligible for quick retries: %+v", pending)
			}
			pending, err = db.Read().ListISRCEnrichmentUncheckedTracks(ctx, storedb.ListISRCEnrichmentUncheckedTracksParams{
				NowMS: optionalTime(time.Now().Add(lookupItemLongRetry + time.Minute)), BatchSize: lookupBatch,
			})
			must(t, err)
			if len(pending) != 2 {
				t.Fatalf("tracks were not scheduled for a later retry: %+v", pending)
			}
			break
		}
		if len(pending) != 2 {
			t.Fatalf("unexpected deferred tracks: %+v", pending)
		}
		must(t, db.Write(ctx, func(tx *storage.Tx) error {
			for _, track := range pending {
				if track.Attempts != attempt {
					t.Fatalf("%s has %d attempts, want %d", track.SpotifyID, track.Attempts, attempt)
				}
				if err := tx.RecordISRCEnrichmentLookup(ctx, storedb.RecordISRCEnrichmentLookupParams{
					TrackID: track.ID, Attempts: track.Attempts,
					FetchedAtMS: time.Now().UnixMilli(), RetryAtMS: optionalTime(time.Now().Add(-time.Second)),
				}); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	want := []string{"malformed", "wrong-link", "gone", "relinked", "malformed", "wrong-link", "malformed", "wrong-link"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("Spotify lookups %v, want %v", calls, want)
	}
}

func newISRCFixtureClient(t *testing.T, db *storage.Store, user int64, transport transportFunc) (*spotify.Client, *spotify.Queue) {
	t.Helper()
	ctx := t.Context()
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
			UserID: user, AccessToken: sql.NullString{String: "fake", Valid: true},
			ExpiresAtMS: optionalTime(time.Now().Add(time.Hour)), TokenType: "Bearer",
		})
		return err
	}))
	store := spotifydb.New(db)
	queue, err := spotify.NewQueue(ctx, store, transport, 0, nil)
	must(t, err)
	return spotify.NewClient(queue, store, spotify.OAuthConfig{}), queue
}

func TestISRCProviderFailureDoesNotSweepBacklog(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			db, user := testStore(t)
			ctx := t.Context()
			addTrack(t, db, "blocked", "", "{}")
			addTrack(t, db, "next", "", "{}")
			var calls int
			client, queue := newISRCFixtureClient(t, db, user, func(*http.Request) (*http.Response, error) {
				calls++
				return response(status, "{}"), nil
			})
			s := New(db, client, nil, nil, nil)
			must(t, s.StartISRC(ctx, "admin"))
			job, err := db.Read().GetISRCEnrichmentJob(ctx)
			must(t, err)
			must(t, s.recordLookupState(ctx, job, "running", time.Time{}, 0))
			delay, err := s.stepISRC(ctx)
			var providerError *spotify.HTTPError
			if delay != errorInterval || !errors.As(err, &providerError) || providerError.StatusCode != status {
				t.Fatalf("unexpected lookup backoff: %v, %v", delay, err)
			}
			must(t, queue.Drain(ctx))
			progress, err := s.ISRCStatus(ctx)
			must(t, err)
			if calls != 1 || progress.LookupState != "retry" || progress.Checked != 0 || progress.Remaining != 2 {
				t.Fatalf("provider failure advanced the backlog: calls=%d progress=%+v", calls, progress)
			}
			eligible, err := db.Read().ListISRCEnrichmentUncheckedTracks(ctx, storedb.ListISRCEnrichmentUncheckedTracksParams{
				NowMS: optionalTime(time.Now()), BatchSize: lookupBatch,
			})
			must(t, err)
			if len(eligible) != 2 || eligible[0].Attempts != 0 || eligible[1].Attempts != 0 {
				t.Fatalf("outage consumed per-track attempts: %+v", eligible)
			}
			addTrack(t, db, "third", "", "{}")
			addTrack(t, db, "fourth", "", "{}")
			for attempt := 2; attempt <= lookupQuickAttempts+maxProviderBackoff+1; attempt++ {
				job, err := db.Read().GetISRCEnrichmentJob(ctx)
				must(t, err)
				must(t, s.recordLookupState(ctx, job, "retry", time.Now().Add(-time.Second), 0))
				s = New(db, client, nil, nil, nil)
				delay, err := s.stepISRC(ctx)
				want := errorInterval << min(max(attempt-lookupQuickAttempts, 0), maxProviderBackoff)
				if delay != want || calls != attempt || !errors.As(err, &providerError) {
					t.Fatalf("outage attempt %d: calls %d, delay %v, error %v", attempt, calls, delay, err)
				}
				must(t, queue.Drain(ctx))
			}
			progress, err = s.ISRCStatus(ctx)
			must(t, err)
			if progress.Checked != 0 || progress.Remaining != 4 {
				t.Fatalf("outage marked unknown recordings as checked: %+v", progress)
			}
		})
	}
}

func TestISRCLookupsYieldBetweenTracksAndApplyContinues(t *testing.T) {
	db, _ := testStore(t)
	ctx := t.Context()
	addTrack(t, db, "first", "", "{}")
	addTrack(t, db, "second", "", "{}")
	const code = "USXXX1234567"
	active := false
	var calls []string
	client := lookupFunc(func(_ context.Context, _, id string, _ time.Duration) (string, error) {
		calls = append(calls, id)
		active = true
		return code, nil
	})
	s := New(db, client, nil, nil, func() bool { return active })
	must(t, s.StartISRC(ctx, "admin"))
	delay, err := s.stepISRC(ctx)
	must(t, err)
	if delay != lookupImportWait || !reflect.DeepEqual(calls, []string{"first"}) {
		t.Fatalf("lookup did not yield after an import started: delay=%v calls=%v", delay, calls)
	}
	must(t, s.ApplyISRC(ctx))
	s = New(db, client, nil, nil, func() bool { return active })
	for range 2 {
		delay, err := s.stepISRC(ctx)
		must(t, err)
		if delay != 0 {
			t.Fatalf("apply paused during an import: delay=%v", delay)
		}
	}
	status, err := s.ISRCStatus(ctx)
	must(t, err)
	if status.Applying || status.ApplyCompletedAt.IsZero() || status.ISRCsStored != 1 || status.Remaining != 1 {
		t.Fatalf("apply did not finish during an import: %+v", status)
	}
	delay, err = s.stepISRC(ctx)
	must(t, err)
	if delay != lookupImportWait || len(calls) != 1 {
		t.Fatalf("lookup resumed before the import finished: delay=%v calls=%v", delay, calls)
	}
	active = false
	_, err = s.stepISRC(ctx)
	must(t, err)
	if !reflect.DeepEqual(calls, []string{"first", "second"}) {
		t.Fatalf("lookup did not resume after the import finished: %v", calls)
	}
}

func seedArtists(t *testing.T, db *storage.Store, ids ...string) {
	t.Helper()
	must(t, db.Write(t.Context(), func(tx *storage.Tx) error {
		for _, id := range ids {
			if _, err := tx.UpsertArtist(t.Context(), storedb.UpsertArtistParams{SpotifyID: id}); err != nil {
				return err
			}
		}
		return nil
	}))
}

type countedBody struct {
	io.Reader
	bytes  int
	closed bool
}

func (b *countedBody) Read(buf []byte) (int, error) {
	n, err := b.Reader.Read(buf)
	b.bytes += n
	return n, err
}

func (b *countedBody) Close() error {
	b.closed = true
	return nil
}

func TestMusicBrainzDefersBadArtistsAndDrainsBoundedBodies(t *testing.T) {
	db, _ := testStore(t)
	ctx := t.Context()
	seedArtists(t, db, "malformed", "bad-http", "oversized", "good")
	bad := &countedBody{Reader: strings.NewReader("some error details")}
	large := &countedBody{Reader: strings.NewReader(strings.Repeat("x", maxMusicBrainzBody+100))}
	client := NewMusicBrainzClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		if ua := req.Header.Get("User-Agent"); !strings.HasPrefix(ua, "YourSpotify/") ||
			!strings.HasSuffix(ua, " (https://github.com/Kirari04/your_spotify)") {
			t.Errorf("unexpected default MusicBrainz user agent %q", ua)
		}
		if req.URL.Path == "/ws/2/artist/good-mbid" {
			return response(http.StatusOK, `{"genres":[{"name":"jazz","count":1}]}`), nil
		}
		switch req.URL.Query().Get("resource") {
		case "https://open.spotify.com/artist/malformed":
			return response(http.StatusOK, `{"relations":true}`), nil
		case "https://open.spotify.com/artist/bad-http":
			return &http.Response{StatusCode: http.StatusUnprocessableEntity, Body: bad}, nil
		case "https://open.spotify.com/artist/oversized":
			return &http.Response{StatusCode: http.StatusOK, Body: large}, nil
		case "https://open.spotify.com/artist/good":
			return response(http.StatusOK, `{"relations":[{"artist":{"id":"good-mbid"}}]}`), nil
		}
		return nil, fmt.Errorf("unexpected MusicBrainz request %s", req.URL)
	})}, "")
	client.interval = 0
	s := New(db, nil, client, nil, nil)
	count, err := s.enrichMusicBrainzBatch(ctx)
	must(t, err)
	if count != 4 || !bad.closed || bad.bytes != len("some error details") || !large.closed || large.bytes != maxMusicBrainzBody+1 {
		t.Fatalf("count=%d error body=%+v oversized body=%+v", count, bad, large)
	}
	genres, err := s.ArtistGenres(ctx, "good")
	must(t, err)
	if !reflect.DeepEqual(genres, []string{"jazz"}) {
		t.Fatalf("later artist genres: %v", genres)
	}
	for _, elapsed := range []time.Duration{0, musicBrainzEmptyRetry + time.Minute} {
		artists, err := db.Read().ListMusicBrainzEnrichmentArtists(ctx, storedb.ListMusicBrainzEnrichmentArtistsParams{
			NowMS: optionalTime(time.Now().Add(elapsed)), BatchSize: musicBrainzBatch,
		})
		must(t, err)
		want := 0
		if elapsed > 0 {
			want = 3
		}
		if len(artists) != want {
			t.Fatalf("after %v eligible artists = %+v, want %d", elapsed, artists, want)
		}
	}
}

func TestMusicBrainzPreservesServiceWideFailures(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusUnauthorized, http.StatusForbidden, http.StatusOK, 0} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			db, _ := testStore(t)
			ctx := t.Context()
			seedArtists(t, db, "blocked", "next")
			calls := 0
			transportErr := errors.New("synthetic transport failure")
			client := NewMusicBrainzClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if status == 0 {
					return nil, transportErr
				}
				if status == http.StatusOK {
					return response(status, "<html>Maintenance</html>"), nil
				}
				res := response(status, "busy")
				res.Header.Set("Retry-After", "7200")
				return res, nil
			})}, "")
			client.interval = 0
			s := New(db, nil, client, nil, nil)
			count, err := s.enrichMusicBrainzBatch(ctx)
			var httpErr *musicBrainzHTTPError
			if status == 0 && !errors.Is(err, transportErr) ||
				status == http.StatusOK && (err == nil || errors.Is(err, errMusicBrainzItem)) ||
				status >= 400 && (!errors.As(err, &httpErr) || httpErr.status != status || time.Until(httpErr.retryAfter) < time.Hour) {
				t.Fatalf("incorrect whole-service error: %v", err)
			}
			artists, err := db.Read().ListMusicBrainzEnrichmentArtists(ctx, storedb.ListMusicBrainzEnrichmentArtistsParams{
				NowMS: optionalTime(time.Now()), BatchSize: musicBrainzBatch,
			})
			must(t, err)
			if calls != 1 || count != 0 || len(artists) != 2 {
				t.Fatalf("batch advanced during a service failure: calls=%d count=%d candidates=%+v", calls, count, artists)
			}
		})
	}
}

func TestISRCProviderFailureEventuallyAllowsLaterTracks(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			db, _ := testStore(t)
			ctx := t.Context()
			blocked := addTrack(t, db, "blocked", "", "{}")
			addTrack(t, db, "healthy", "", "{}")
			var calls []string
			outage := true
			client := lookupFunc(func(_ context.Context, _, id string, _ time.Duration) (string, error) {
				calls = append(calls, id)
				if id == "blocked" && outage {
					return "", &spotify.HTTPError{StatusCode: status}
				}
				return "USXXX1234567", nil
			})
			s := New(db, client, nil, nil, nil)
			must(t, s.StartISRC(ctx, "admin"))
			for range lookupQuickAttempts {
				// Recreate the service between failures. Keep the durable streak
				// and advance only the clock check for the job-wide cooldown.
				s = New(db, client, nil, nil, nil)
				delay, err := s.stepISRC(ctx)
				var provider *spotify.HTTPError
				if delay != errorInterval || !errors.As(err, &provider) {
					t.Fatalf("expected provider cooldown, got %v, %v", delay, err)
				}
				before := len(calls)
				_, err = s.stepISRC(ctx)
				must(t, err)
				if len(calls) != before {
					t.Fatal("provider cooldown did not prevent a new request")
				}
				job, err := db.Read().GetISRCEnrichmentJob(ctx)
				must(t, err)
				must(t, s.recordLookupState(ctx, job, "retry", time.Now().Add(-time.Second), 0))
			}
			_, err := s.stepISRC(ctx)
			must(t, err)
			progress, err := s.ISRCStatus(ctx)
			must(t, err)
			if !reflect.DeepEqual(calls, []string{"blocked", "blocked", "blocked", "healthy"}) ||
				progress.Found != 1 || progress.None != 0 || progress.Remaining != 1 {
				t.Fatalf("later track did not advance: %v %+v", calls, progress)
			}
			outage = false
			must(t, db.Write(ctx, func(tx *storage.Tx) error {
				return tx.RecordISRCEnrichmentLookup(ctx, storedb.RecordISRCEnrichmentLookupParams{
					TrackID: blocked, RetryAtMS: optionalTime(time.Now().Add(-time.Second)),
				})
			}))
			_, err = s.stepISRC(ctx)
			must(t, err)
			progress, err = s.ISRCStatus(ctx)
			must(t, err)
			if progress.Found != 2 || progress.None != 0 || progress.Remaining != 0 {
				t.Fatalf("deferred track did not recover: %+v", progress)
			}
		})
	}
}
