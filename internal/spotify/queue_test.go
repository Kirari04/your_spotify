package spotify

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

type requestMemory struct {
	block  Block
	events []RequestEvent
	limits BudgetLimits
	hours  []UsageHour
	recent []RecentBucket
}

func (m *requestMemory) LoadBlock(context.Context) (Block, error) { return m.block, nil }

func (m *requestMemory) ReadBudget(_ context.Context, now time.Time) (BudgetRecords, error) {
	records := BudgetRecords{Limits: m.limits, Hours: slices.Clone(m.hours), Recent: slices.Clone(m.recent)}
	for _, e := range m.events {
		bucket := UsageHour{Hour: e.SentAt.Truncate(time.Hour), Total: 1}
		if e.Source.IsBackground() {
			bucket.Background = 1
		}
		records.Hours = append(records.Hours, bucket)
		records.Recent = append(records.Recent, RecentBucket{Start: e.SentAt.Truncate(RecentBucketSize), Total: 1})
	}
	return records, nil
}

func (m *requestMemory) RecordRequest(_ context.Context, e RequestEvent) error {
	m.events = append(m.events, e)
	if e.Limit != nil && e.Limit.Block.Until.After(m.block.Until) {
		m.block = e.Limit.Block
	}
	return nil
}

func testQueue(t *testing.T, store RequestStore, transport roundTripFunc, delay time.Duration) *Queue {
	t.Helper()
	queue, err := NewQueue(t.Context(), store, transport, delay, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return queue
}

func queueGet(ctx context.Context, q *Queue, path string, opts RequestOptions) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+path, nil)
	if err != nil {
		return err
	}
	res, err := q.do(req, opts, false)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func TestQueueRetryPriorityAndThrottle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		first := make(chan struct{})
		release := make(chan struct{})
		var paths []string
		var sent []time.Duration
		store := &requestMemory{}
		q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
			paths = append(paths, req.URL.Path)
			sent = append(sent, time.Since(start))
			if len(paths) == 1 {
				close(first)
				<-release
				res := jsonResponse(429, `{"error":{"message":"slow down"}}`)
				res.Header.Set("Retry-After", "3")
				return res, nil
			}
			return jsonResponse(204, ""), nil
		}, DefaultMinDelay)
		done := make(chan error, 3)
		go func() { done <- queueGet(t.Context(), q, "/tracks", RequestOptions{Source: SourceImport}) }()
		<-first
		go func() { done <- queueGet(t.Context(), q, "/me/player", RequestOptions{Source: SourcePolling}) }()
		go func() { done <- queueGet(t.Context(), q, "/me", RequestOptions{Priority: PriorityHigh}) }()
		synctest.Wait()
		close(release)
		for range 3 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}

		wantPaths := []string{"/v1/tracks", "/v1/me", "/v1/tracks", "/v1/me/player"}
		wantSent := []time.Duration{0, 5 * time.Second, 7 * time.Second, 9 * time.Second}
		if !slices.Equal(paths, wantPaths) || !slices.Equal(sent, wantSent) {
			t.Fatalf("sent %v at %v, want %v at %v", paths, sent, wantPaths, wantSent)
		}
		if e := store.events[0]; e.Outcome != OutcomeRetried429 || e.Source != SourceImport || e.Limit.GaveUp {
			t.Fatalf("first attempt = %+v, limit %+v", e, e.Limit)
		}
		if e := store.events[3]; e.Source != SourcePolling || e.Outcome != OutcomeOK {
			t.Fatalf("last attempt = %+v", e)
		}
	})
}

func TestQueuePersistsAndRestoresGlobalBlocks(t *testing.T) {
	cases := []struct {
		name, retryAfter, body string
		kind                   Outcome
		delay                  time.Duration
	}{
		{"ban", "7200", `{}`, OutcomeBan, 2 * time.Hour},
		{"quota", "2", `{"error":{"reason":"QUOTA_EXCEEDED"}}`, OutcomeQuota, time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now().UTC()
				store := &requestMemory{}
				hits := 0
				transport := func(*http.Request) (*http.Response, error) {
					hits++
					if hits > 1 {
						return jsonResponse(200, "{}"), nil
					}
					res := jsonResponse(429, tc.body)
					res.Header.Set("Retry-After", tc.retryAfter)
					return res, nil
				}
				q := testQueue(t, store, transport, DefaultMinDelay)
				err := queueGet(t.Context(), q, "/tracks/abc0123456789ABCDEFGHI?secret=hidden", RequestOptions{})
				var limited *RateLimitedError
				if !errors.As(err, &limited) || limited.Kind != tc.kind || !limited.Until.Equal(start.Add(tc.delay)) {
					t.Fatalf("limit = %v, want %v for %v", err, tc.kind, tc.delay)
				}
				restored := testQueue(t, store, transport, DefaultMinDelay)
				err = queueGet(t.Context(), restored, "/me", RequestOptions{Priority: PriorityHigh})
				if !errors.As(err, &limited) || hits != 1 || len(store.events) != 1 {
					t.Fatalf("restored queue returned %v with %d attempts (%d recorded)", err, hits, len(store.events))
				}
				if got := store.events[0].Endpoint; got != "/tracks/{id}" {
					t.Fatalf("recorded endpoint = %q", got)
				}
				time.Sleep(tc.delay)
				if err := queueGet(t.Context(), restored, "/me", RequestOptions{}); err != nil || hits != 2 {
					t.Fatalf("after limit: %d attempts, error %v", hits, err)
				}
			})
		})
	}
}

func TestQueueGivesUpShort429WithoutPersistingBlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		store := &requestMemory{}
		q := testQueue(t, store, func(*http.Request) (*http.Response, error) {
			return jsonResponse(429, "{}"), nil
		}, 0)
		err := queueGet(t.Context(), q, "/me", RequestOptions{})
		var limit *RateLimitedError
		if !errors.As(err, &limit) || limit.Kind != OutcomeRetried429 || !limit.Until.Equal(start.Add(6*time.Second)) {
			t.Fatalf("limit = %v", err)
		}
		if len(store.events) != 6 || !store.events[5].Limit.GaveUp || !store.block.Until.IsZero() {
			t.Fatalf("attempts = %d, block = %+v", len(store.events), store.block)
		}
	})
}

func TestQueueDoesNotReplayWriteAndStillHonorsRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		store := &requestMemory{}
		q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodPost {
				res := jsonResponse(429, "{}")
				res.Header.Set("Retry-After", "3")
				return res, nil
			}
			return jsonResponse(200, "{}"), nil
		}, DefaultMinDelay)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, apiBase+"/me/playlists", nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = q.do(req, RequestOptions{NoRetry429: true}, false)
		limit, ok := errors.AsType[*RateLimitedError](err)
		if !ok || !limit.Until.Equal(start.Add(3*time.Second)) || len(store.events) != 1 || !store.events[0].Limit.GaveUp {
			t.Fatalf("write attempts = %v, error = %v", store.events, err)
		}
		if err := queueGet(t.Context(), q, "/me/playlists", RequestOptions{}); err != nil || len(store.events) != 2 {
			t.Fatalf("read attempts = %v, error = %v", store.events, err)
		}
		if sent := store.events[1].SentAt.Sub(start); sent != 5*time.Second {
			t.Fatalf("read was sent after %v, want 5s", sent)
		}
	})
}

func TestCanceledWriteReportsWhetherItDispatched(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan struct{})
		q := testQueue(t, &requestMemory{}, func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/queued") {
				t.Error("canceled queued write was dispatched")
				return nil, errors.New("unexpected write")
			}
			close(started)
			<-req.Context().Done()
			return nil, req.Context().Err()
		}, 0)
		submit := func(path string) (context.CancelFunc, <-chan queueResult) {
			ctx, cancel := context.WithCancel(t.Context())
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan queueResult, 1)
			go func() { done <- q.submit(req, RequestOptions{NoRetry429: true}, false) }()
			return cancel, done
		}
		cancelInFlight, inFlight := submit("/in-flight")
		defer cancelInFlight()
		<-started
		cancelQueued, queued := submit("/queued")
		defer cancelQueued()
		synctest.Wait()
		cancelQueued()
		if got := <-queued; got.dispatched || !errors.Is(got.err, context.Canceled) {
			t.Fatalf("queued write returned %+v", got)
		}
		cancelInFlight()
		if got := <-inFlight; !got.dispatched || !errors.Is(got.err, context.Canceled) {
			t.Fatalf("dispatched write returned %+v", got)
		}
		if err := q.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestQueueBudgetIncludesEveryAttemptAndOnlyPausesBackground(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hour := time.Now().UTC().Truncate(time.Hour)
		store := &requestMemory{limits: BudgetLimits{Daily: 500}, hours: []UsageHour{
			{Hour: hour.Add(-25 * time.Hour), Total: 999},
			{Hour: hour, Total: 250},
			{Hour: hour.Add(-24 * time.Hour), Total: 249, Background: 100},
			{Hour: hour.Add(time.Hour), Total: 999},
		}}
		q := testQueue(t, store, func(*http.Request) (*http.Response, error) {
			if len(store.events) == 0 {
				return jsonResponse(429, "{}"), nil
			}
			return jsonResponse(204, ""), nil
		}, 0)
		err := queueGet(t.Context(), q, "/tracks", RequestOptions{Source: SourceISRC})
		var budget *BudgetExceededError
		if !errors.As(err, &budget) || budget.Used != 500 || budget.Background != 101 || !budget.Until.Equal(hour.Add(25*time.Hour)) {
			t.Fatalf("budget = %+v, error %v", budget, err)
		}
		if err := queueGet(t.Context(), q, "/me/player", RequestOptions{Source: SourcePolling}); err != nil {
			t.Fatal(err)
		}
		if len(store.events) != 2 || store.events[1].Source != SourcePolling {
			t.Fatalf("events = %+v", store.events)
		}
	})
}

func TestQueueHourlyLimitPausesOnlyBackgroundAndSpotifyBlockWins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hour := time.Now().UTC().Truncate(time.Hour)
		store := &requestMemory{
			limits: BudgetLimits{Daily: 4500, Hourly: 50},
			hours:  []UsageHour{{Hour: hour, Total: 49, Background: 10}},
			recent: []RecentBucket{{Start: hour, Total: 49}},
		}
		q := testQueue(t, store, func(*http.Request) (*http.Response, error) {
			return jsonResponse(204, ""), nil
		}, 0)
		// The 50th attempt is allowed, then background work pauses locally.
		if err := queueGet(t.Context(), q, "/tracks", RequestOptions{Source: SourceImport}); err != nil {
			t.Fatal(err)
		}
		err := queueGet(t.Context(), q, "/tracks", RequestOptions{Source: SourceCatalog})
		var budget *BudgetExceededError
		if !errors.As(err, &budget) || budget.Exhausted != BudgetHourly || budget.HourlyUsed != 50 ||
			!budget.Until.Equal(hour.Add(time.Hour+RecentBucketSize)) {
			t.Fatalf("budget = %+v, error %v", budget, err)
		}
		// Polling and sign-in are counted but never paused by the limits.
		for _, source := range []Source{SourcePolling, SourceAlbums, SourceAuth} {
			if err := queueGet(t.Context(), q, "/me", RequestOptions{Source: source, Priority: PriorityHigh}); err != nil {
				t.Fatalf("%s: %v", source, err)
			}
		}
		if len(store.events) != 4 {
			t.Fatalf("recorded %d attempts, want only the sent ones", len(store.events))
		}

		// A Spotify block takes precedence over the local pause.
		q.block = Block{Until: time.Now().Add(3 * time.Hour), Kind: OutcomeBan}
		err = queueGet(t.Context(), q, "/tracks", RequestOptions{Source: SourceImport})
		var limited *RateLimitedError
		if !errors.As(err, &limited) || errors.As(err, &budget) || !limited.Until.Equal(q.block.Until) {
			t.Fatalf("blocked background request returned %v", err)
		}
	})
}

type stalledBudgetStore struct {
	requestMemory
	reading chan struct{}
}

func (s *stalledBudgetStore) ReadBudget(ctx context.Context, _ time.Time) (BudgetRecords, error) {
	close(s.reading)
	<-ctx.Done()
	return BudgetRecords{}, ctx.Err()
}

func TestQueueUnblocksPriorityTrafficAfterBudgetReadTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		store := &stalledBudgetStore{reading: make(chan struct{})}
		q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != "/v1/me" || time.Since(start) != recordTimeout {
				t.Errorf("sent %s after %v", req.URL.Path, time.Since(start))
			}
			return jsonResponse(204, ""), nil
		}, DefaultMinDelay)
		background := make(chan error, 1)
		go func() { background <- queueGet(t.Context(), q, "/tracks", RequestOptions{Source: SourceImport}) }()
		<-store.reading
		if err := queueGet(t.Context(), q, "/me", RequestOptions{Priority: PriorityHigh}); err != nil {
			t.Fatal(err)
		}
		if err := <-background; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stalled budget read returned %v", err)
		}
		if len(store.events) != 1 {
			t.Fatalf("recorded %d requests, want one", len(store.events))
		}
	})
}

func TestQueueTimeoutCountsAndCanceledQueuedRequestIsUnsent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &requestMemory{}
		q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}, 0)
		first := make(chan error, 1)
		go func() { first <- queueGet(t.Context(), q, "/me", RequestOptions{}) }()
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		canceled := make(chan error, 1)
		go func() { canceled <- queueGet(ctx, q, "/tracks", RequestOptions{}) }()
		synctest.Wait()
		cancel()
		if err := <-canceled; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled request: %v", err)
		}
		if err := <-first; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("timed out request: %v", err)
		}
		if len(store.events) != 1 || store.events[0].Outcome != OutcomeError {
			t.Fatalf("events = %+v", store.events)
		}
	})
}

type delayedRequestRecord struct {
	requestMemory
	recording, release chan struct{}
}

func (s *delayedRequestRecord) RecordRequest(ctx context.Context, event RequestEvent) error {
	close(s.recording)
	select {
	case <-s.release:
		return s.requestMemory.RecordRequest(ctx, event)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestClientDrainWaitsForCanceledAttemptBookkeeping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &delayedRequestRecord{recording: make(chan struct{}), release: make(chan struct{})}
		q := testQueue(t, store, func(*http.Request) (*http.Response, error) {
			return jsonResponse(204, ""), nil
		}, DefaultMinDelay)
		client := testClient(q, &credentialMemory{})
		start := time.Now()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 2)
		go func() { done <- queueGet(ctx, q, "/me", RequestOptions{}) }()
		<-store.recording
		go func() { done <- queueGet(ctx, q, "/tracks", RequestOptions{}) }()
		synctest.Wait()
		cancel()
		for range 2 {
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled caller returned %v", err)
			}
		}
		drained := make(chan error, 1)
		go func() { drained <- client.Drain(t.Context()) }()
		synctest.Wait()
		select {
		case err := <-drained:
			t.Fatalf("drain returned %v before recording the attempt", err)
		default:
		}
		close(store.release)
		if err := <-drained; err != nil {
			t.Fatal(err)
		}
		if len(store.events) != 1 || store.events[0].Endpoint != "/me" || time.Since(start) != 0 {
			t.Fatalf("drain finished after %v with events %+v", time.Since(start), store.events)
		}
	})
}
