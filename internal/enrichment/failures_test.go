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
	for _, id := range []string{"malformed", "wrong-link", "forbidden", "transient", "relinked"} {
		addTrack(t, db, id, "", "{}")
	}
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
			UserID: user, AccessToken: sql.NullString{String: "fake", Valid: true},
			ExpiresAtMS: optionalTime(time.Now().Add(time.Hour)), TokenType: "Bearer",
		})
		return err
	}))
	var calls []string
	transientCalls := 0
	store := spotifydb.New(db)
	queue, err := spotify.NewQueue(ctx, store, transportFunc(func(req *http.Request) (*http.Response, error) {
		id := strings.TrimPrefix(req.URL.Path, "/v1/tracks/")
		calls = append(calls, id)
		switch id {
		case "malformed":
			return response(http.StatusOK, `{"id":`), nil
		case "wrong-link":
			return response(http.StatusOK, `{"id":"other","linked_from":{"id":"unrelated"},"external_ids":{"isrc":"BAD"}}`), nil
		case "forbidden":
			return response(http.StatusForbidden, `{}`), nil
		case "transient":
			transientCalls++
			if transientCalls == 1 {
				return response(http.StatusBadGateway, `{}`), nil
			}
			return response(http.StatusOK, `{"id":"transient","external_ids":{"isrc":"USXXX1234568"}}`), nil
		case "relinked":
			return response(http.StatusOK, `{"id":"market-version","linked_from":{"id":"relinked"},"external_ids":{"isrc":"US-XXX-1234567"}}`), nil
		default:
			return nil, fmt.Errorf("unexpected Spotify request %s", req.URL.Path)
		}
	}), 0, nil)
	must(t, err)
	client := spotify.NewClient(queue, store, spotify.OAuthConfig{})
	s := New(db, client, nil, nil, nil)
	must(t, s.StartISRC(ctx, "admin"))
	job, err := db.Read().GetISRCEnrichmentJob(ctx)
	must(t, err)
	must(t, s.recordLookupState(ctx, job, "running", time.Time{}, 0))

	for attempt := int64(1); attempt <= lookupMaxAttempts; attempt++ {
		s = New(db, client, nil, nil, nil)
		_, err := s.stepISRC(ctx)
		must(t, err)
		must(t, queue.Drain(ctx))
		status, err := s.ISRCStatus(ctx)
		must(t, err)
		wantFound, wantNone, wantRemaining := int64(1), int64(0), int64(4)
		if attempt == 2 {
			wantFound, wantRemaining = 2, 3
		}
		if attempt == lookupMaxAttempts {
			wantFound, wantNone, wantRemaining = 2, 3, 0
		}
		if status.LookupState != "running" || status.Found != wantFound || status.None != wantNone ||
			status.Checked != wantFound+wantNone || status.Remaining != wantRemaining {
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
		if len(pending) != int(wantRemaining) {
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
	want := []string{"malformed", "wrong-link", "forbidden", "transient", "relinked",
		"malformed", "wrong-link", "forbidden", "transient", "malformed", "wrong-link", "forbidden"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("Spotify lookups %v, want %v", calls, want)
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
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable, 0} {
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
				res := response(status, "busy")
				res.Header.Set("Retry-After", "7200")
				return res, nil
			})}, "")
			client.interval = 0
			s := New(db, nil, client, nil, nil)
			count, err := s.enrichMusicBrainzBatch(ctx)
			var httpErr *musicBrainzHTTPError
			if status == 0 && !errors.Is(err, transportErr) ||
				status != 0 && (!errors.As(err, &httpErr) || httpErr.status != status || time.Until(httpErr.retryAfter) < time.Hour) {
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
