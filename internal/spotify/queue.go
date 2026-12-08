package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultMinDelay = 2 * time.Second
	maxShortDelay   = 30 * time.Second
	minQuotaDelay   = time.Minute
	max429Retries   = 5
	requestTimeout  = 30 * time.Second
	recordTimeout   = 5 * time.Second
	responseBodyMax = 8 << 20
	limitLogBodyMax = 500
)

type Priority bool

const (
	PriorityNormal Priority = false
	PriorityHigh   Priority = true
)

type RequestOptions struct {
	Source   Source
	Priority Priority
	// Slowdown is the optional delay applied before each background job API call.
	Slowdown time.Duration
	// NoRetry429 returns the first rate-limit response to the caller.
	NoRetry429 bool
	// RedactRateLimitDetails omits provider headers and bodies from diagnostics.
	RedactRateLimitDetails bool
}

type HTTPError struct {
	StatusCode int
	// Reason is a documented Spotify error reason such as PREMIUM_REQUIRED, or empty.
	Reason string
}

var errorReasonPattern = regexp.MustCompile(`^[A-Z][A-Z_]{0,63}$`)

// errorReason keeps only a well-formed reason code, so provider messages and
// user data never reach callers.
func errorReason(body io.Reader) string {
	var response struct {
		Error struct {
			Reason string `json:"reason"`
		} `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(body, limitLogBodyMax*8)).Decode(&response) != nil {
		return ""
	}
	if errorReasonPattern.MatchString(response.Error.Reason) {
		return response.Error.Reason
	}
	return ""
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("Spotify returned HTTP %d", e.StatusCode)
}

type RateLimitedError struct {
	Until time.Time
	Kind  Outcome // OutcomeRetried429, OutcomeBan or OutcomeQuota
}

func (e *RateLimitedError) Error() string {
	return "Spotify requests are rate limited until " + e.Until.UTC().Format(time.RFC3339)
}

// BudgetExceededError is a local pause of background requests. Spotify has
// not limited the app, and polling and sign-in continue.
type BudgetExceededError struct {
	BudgetUsage
}

func (e *BudgetExceededError) Error() string {
	return "Spotify " + string(e.Exhausted) + " background request budget exhausted until " + e.Until.Format(time.RFC3339)
}

type queuedRequest struct {
	req     *http.Request
	opts    RequestOptions
	auth    bool
	retries int
	done    chan queueResult
	// Guarded by Queue.mu and set at the point where a send becomes possible.
	dispatched bool
}

type queueResult struct {
	res        *http.Response
	err        error
	dispatched bool
}

// Queue serializes Web API and OAuth attempts for the entire Spotify application.
type Queue struct {
	store     RequestStore
	transport http.RoundTripper
	minDelay  time.Duration
	logger    *slog.Logger

	mu       sync.Mutex
	high     []*queuedRequest
	normal   []*queuedRequest
	drained  chan struct{} // nil while idle
	nextSend time.Time
	block    Block
}

// NewQueue loads persisted rate-limit state using ctx. Pass DefaultMinDelay
// for the legacy default. A zero delay disables spacing between attempts.
// A nil transport uses the default HTTP transport.
func NewQueue(ctx context.Context, store RequestStore, transport http.RoundTripper, minDelay time.Duration, logger *slog.Logger) (*Queue, error) {
	block, err := store.LoadBlock(ctx)
	if err != nil {
		return nil, fmt.Errorf("restore Spotify block: %w", err)
	}
	if transport == nil {
		transport = http.DefaultTransport
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Queue{store: store, transport: transport, minDelay: max(minDelay, 0), logger: logger, block: block}, nil
}

func (q *Queue) Block() Block {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.block.Until.After(time.Now()) {
		return q.block
	}
	return Block{}
}

// Drain waits for queued requests and their attempt bookkeeping. Stop request
// producers before calling it so the queue stays idle after it returns.
func (q *Queue) Drain(ctx context.Context) error {
	q.mu.Lock()
	done := q.drained
	q.mu.Unlock()
	return waitDrained(ctx, done)
}

func waitDrained(ctx context.Context, done <-chan struct{}) error {
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (q *Queue) do(req *http.Request, opts RequestOptions, auth bool) (*http.Response, error) {
	result := q.submit(req, opts, auth)
	return result.res, result.err
}

func (q *Queue) submit(req *http.Request, opts RequestOptions, auth bool) queueResult {
	if req.Body != nil {
		defer req.Body.Close()
		if req.GetBody == nil {
			return queueResult{err: errors.New("Spotify request body must be replayable")}
		}
	}
	if err := req.Context().Err(); err != nil {
		return queueResult{err: err}
	}
	if block := q.Block(); !block.Until.IsZero() {
		return queueResult{err: &RateLimitedError{Until: block.Until, Kind: block.Kind}}
	}
	item := &queuedRequest{req: req, opts: opts, auth: auth, done: make(chan queueResult, 1)}
	q.mu.Lock()
	pending := q.pending(opts.Priority)
	*pending = append(*pending, item)
	if q.drained == nil {
		q.drained = make(chan struct{})
		go q.run()
	}
	q.mu.Unlock()

	var result queueResult
	select {
	case result = <-item.done:
	case <-req.Context().Done():
		result.err = req.Context().Err()
	}
	q.mu.Lock()
	result.dispatched = item.dispatched
	q.mu.Unlock()
	return result
}

// pending is used with the mutex held.
func (q *Queue) pending(priority Priority) *[]*queuedRequest {
	if priority == PriorityHigh {
		return &q.high
	}
	return &q.normal
}

func (q *Queue) run() {
	for {
		q.mu.Lock()
		pending := &q.high
		if len(*pending) == 0 {
			pending = &q.normal
		}
		if len(*pending) == 0 {
			close(q.drained)
			q.drained = nil
			q.mu.Unlock()
			return
		}

		block := q.block
		blocked := block.Until.After(time.Now())
		item := (*pending)[0]
		// Choose the item after the wait so new high-priority work can pass it.
		if delay := time.Until(q.nextSend); !blocked && delay > 0 && item.req.Context().Err() == nil {
			q.mu.Unlock()
			// A canceled head can be discarded immediately during shutdown.
			_ = wait(item.req.Context(), delay)
			continue
		}

		(*pending)[0] = nil
		*pending = (*pending)[1:]
		q.mu.Unlock()

		if err := item.req.Context().Err(); err != nil {
			item.done <- queueResult{err: err}
			continue
		}
		if blocked {
			item.done <- queueResult{err: &RateLimitedError{Until: block.Until, Kind: block.Kind}}
			continue
		}
		if err := q.checkBudget(item.req.Context(), item.opts.Source); err != nil {
			item.done <- queueResult{err: err}
			continue
		}
		result, retry := q.attempt(item)
		if retry {
			q.mu.Lock()
			pending := q.pending(item.opts.Priority)
			*pending = append([]*queuedRequest{item}, *pending...)
			q.mu.Unlock()
			continue
		}
		item.done <- result
	}
}

func (q *Queue) checkBudget(ctx context.Context, source Source) error {
	if !source.IsBackground() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	now := time.Now().UTC()
	records, err := q.store.ReadBudget(ctx, now)
	if err != nil {
		return fmt.Errorf("read Spotify budget: %w", err)
	}
	usage := CalculateBudget(records, now)
	if usage.Exhausted == "" {
		return nil
	}
	return &BudgetExceededError{BudgetUsage: usage}
}

func (q *Queue) attempt(item *queuedRequest) (queueResult, bool) {
	ctx, cancel := context.WithTimeout(item.req.Context(), requestTimeout)
	defer cancel()

	req := item.req.Clone(ctx)
	if req.Body != nil {
		body, err := req.GetBody()
		if err != nil {
			return queueResult{err: err}, false
		}
		req.Body = body
	}
	event := RequestEvent{
		SentAt:   time.Now().UTC(),
		Source:   normalizeSource(item.opts.Source),
		Endpoint: endpointOf(strings.TrimPrefix(req.URL.Path, "/v1")),
	}
	if item.auth {
		event.Source = SourceAuth
		event.Endpoint = req.URL.Host + req.URL.Path
	}

	// Synchronize with the caller returning on cancellation. Once it
	// observes a canceled request before this point, it cannot be sent.
	q.mu.Lock()
	err := item.req.Context().Err()
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		item.dispatched = true
	}
	q.mu.Unlock()
	if err != nil {
		if req.Body != nil {
			req.Body.Close()
		}
		return queueResult{err: err}, false
	}
	res, err := q.transport.RoundTrip(req)
	var body []byte
	if err == nil {
		body, err = io.ReadAll(io.LimitReader(res.Body, responseBodyMax+1))
		res.Body.Close()
		if err == nil && len(body) > responseBodyMax {
			err = errors.New("Spotify response exceeds size limit")
			if res.StatusCode >= 200 && res.StatusCode < 300 {
				err = fmt.Errorf("%w: %w", errInvalidResponse, err)
			}
		}
	}

	finished := time.Now()
	q.nextSend = finished.Add(q.minDelay)
	switch {
	case err != nil:
		event.Outcome = OutcomeError
	case res.StatusCode == http.StatusTooManyRequests:
		until, retry := q.handle429(item, &event, res.Header.Get("Retry-After"), body, finished)
		q.record(ctx, event)
		return queueResult{err: &RateLimitedError{Until: until, Kind: event.Outcome}}, retry
	case res.StatusCode >= 500:
		event.Outcome = OutcomeError
	case res.StatusCode < 200 || res.StatusCode >= 300:
		event.Outcome = OutcomeClientError
	default:
		event.Outcome = OutcomeOK
	}
	q.record(ctx, event)
	if err != nil {
		return queueResult{err: err}, false
	}
	res.Body = io.NopCloser(bytes.NewReader(body))
	return queueResult{res: res}, false
}

func (q *Queue) record(ctx context.Context, event RequestEvent) {
	// Keep the attempt in the counts if the caller canceled in flight.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := q.store.RecordRequest(ctx, event); err != nil {
		q.logger.Warn("Could not record a Spotify request", "outcome", event.Outcome, "source", event.Source, "error", err)
	}
}

func (q *Queue) handle429(item *queuedRequest, event *RequestEvent, header string, body []byte, now time.Time) (time.Time, bool) {
	retryDelay := retryAfter(header, now)
	event.Limit = &LimitDetails{}
	if !item.opts.RedactRateLimitDetails {
		event.Limit.RetryAfter = header
	}
	if !item.auth && !item.opts.RedactRateLimitDetails {
		event.Limit.Body = strings.ToValidUTF8(string(body[:min(len(body), limitLogBodyMax)]), "�")
	}
	switch {
	case isQuotaExceeded(body):
		event.Outcome = OutcomeQuota
		retryDelay = max(retryDelay, minQuotaDelay)
	case retryDelay > maxShortDelay:
		event.Outcome = OutcomeBan
	default:
		event.Outcome = OutcomeRetried429
		retry := !item.opts.NoRetry429 && item.retries < max429Retries
		event.Limit.GaveUp = !retry
		if retry || item.opts.NoRetry429 {
			q.nextSend = q.nextSend.Add(retryDelay)
		}
		if retry {
			item.retries++
		}
		return now.Add(retryDelay).UTC(), retry
	}

	block := Block{Until: now.Add(retryDelay).UTC(), Kind: event.Outcome}
	q.mu.Lock()
	q.block = block
	q.mu.Unlock()
	event.Limit.Block = block
	q.logger.Warn("Spotify blocked requests", "kind", block.Kind, "until", block.Until)
	return block.Until, false
}

func retryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseFloat(value, 64); err == nil && !math.IsNaN(seconds) {
		switch {
		case seconds >= float64(math.MaxInt64)/float64(time.Second):
			return time.Duration(math.MaxInt64)
		case seconds <= 0:
			return 0
		default:
			return time.Duration(seconds * float64(time.Second))
		}
	}
	if until, err := http.ParseTime(value); err == nil {
		return max(until.Sub(now), 0)
	}
	return time.Second
}

func isQuotaExceeded(body []byte) bool {
	var response struct {
		Error struct {
			Reason *string `json:"reason"`
		} `json:"error"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(body, &response) != nil {
		return false
	}
	if response.Error.Reason != nil {
		return *response.Error.Reason == "QUOTA_EXCEEDED"
	}
	return response.Reason == "QUOTA_EXCEEDED"
}

func wait(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
