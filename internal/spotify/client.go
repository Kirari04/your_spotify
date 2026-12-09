package spotify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

const (
	apiBase          = "https://api.spotify.com/v1"
	tokenRefreshLead = 2 * time.Minute
	// A rotating refresh must finish saving even if its initiating request
	// disconnects. The total deadline bounds time spent waiting in the queue.
	refreshTimeout = 2 * time.Minute
)

var (
	ErrReauthRequired     = errors.New("Spotify authorization required")
	ErrInvalidState       = errors.New("invalid Spotify OAuth state")
	ErrCredentialsChanged = errors.New("Spotify credentials changed during refresh")
	errInvalidGrant       = errors.New("Spotify rejected the authorization grant")
	errInvalidResponse    = errors.New("invalid Spotify response")
)

type Credentials struct {
	AccessToken    string
	RefreshToken   string
	ExpiresAt      time.Time
	ReauthRequired bool
	// Revision identifies the stored grant read by LoadCredentials.
	Revision int64
}

type CredentialsStore interface {
	LoadCredentials(ctx context.Context, userID string) (Credentials, error)
	// CompareAndSwapCredentials protects a fresh browser login from an in-flight
	// refresh or reauthorization update. A false result means the row changed.
	CompareAndSwapCredentials(ctx context.Context, userID string, previous, next Credentials) (bool, error)
}

type Profile struct {
	ID          string  `json:"id"`
	DisplayName string  `json:"display_name"`
	Images      []Image `json:"images"`
}

type OAuthConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
}

type Client struct {
	queue *Queue
	store CredentialsStore
	oauth oauth2.Config

	mu      sync.Mutex
	gates   map[string]*userGate
	drained chan struct{} // nil when no credential work holds a gate
}

type userGate struct {
	busy chan struct{}
	refs int
}

func NewClient(queue *Queue, store CredentialsStore, config OAuthConfig) *Client {
	return &Client{
		queue: queue,
		store: store,
		gates: make(map[string]*userGate),
		oauth: oauth2.Config{
			ClientID:     config.ClientID,
			ClientSecret: config.ClientSecret,
			RedirectURL:  config.RedirectURL,
			Scopes: []string{
				"user-read-private",
				"user-read-email",
				"user-read-recently-played",
				"user-read-playback-state",
				"user-modify-playback-state",
				"playlist-read-private",
				"playlist-modify-private",
				"playlist-modify-public",
			},
			Endpoint: oauth2.Endpoint{
				AuthURL:   "https://accounts.spotify.com/authorize",
				TokenURL:  "https://accounts.spotify.com/api/token",
				AuthStyle: oauth2.AuthStyleInParams,
			},
		},
	}
}

// Drain waits for detached credential refreshes and queued attempt
// bookkeeping. Call it after stopping all HTTP and poller work that can use
// the client, and before closing their shared store. The context bounds the
// wait and leaves in-flight work running if the wait expires.
func (c *Client) Drain(ctx context.Context) error {
	c.mu.Lock()
	done := c.drained
	c.mu.Unlock()
	if err := waitDrained(ctx, done); err != nil {
		return err
	}
	// A detached refresh can submit OAuth work until it releases its gate.
	return c.queue.Drain(ctx)
}

// AuthorizationURL creates a fresh state for the caller to store in its OAuth cookie.
func (c *Client) AuthorizationURL() (authorizeURL, state string, err error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", "", fmt.Errorf("generate Spotify OAuth state: %w", err)
	}
	state = hex.EncodeToString(random)
	return c.oauth.AuthCodeURL(state), state, nil
}

// ExchangeCode verifies the callback state before sending the authorization code.
// The caller looks up the profile and saves these credentials when it opens a session.
func (c *Client) ExchangeCode(ctx context.Context, code, state, expectedState string) (Credentials, error) {
	if expectedState == "" || subtle.ConstantTimeCompare([]byte(state), []byte(expectedState)) != 1 {
		return Credentials{}, ErrInvalidState
	}
	if code == "" {
		return Credentials{}, errors.New("missing Spotify authorization code")
	}
	token, err := c.oauth.Exchange(c.oauthContext(ctx, SourceAuth), code)
	if err != nil {
		return Credentials{}, oauthError(err)
	}
	return credentialsFrom(token), nil
}

// Profile reads the account identity for credentials just exchanged during login.
func (c *Client) Profile(ctx context.Context, accessToken string) (Profile, error) {
	var profile Profile
	if accessToken == "" {
		return profile, ErrReauthRequired
	}
	_, err := c.do(ctx, accessToken, http.MethodGet, apiBase+"/me", nil, &profile, RequestOptions{Priority: PriorityHigh})
	if err == nil && profile.ID == "" {
		err = errors.New("Spotify profile has no ID")
	}
	return profile, err
}

// AccountProfile reads the profile of a stored account for the collector.
func (c *Client) AccountProfile(ctx context.Context, userID string) (Profile, error) {
	var profile Profile
	err := c.Do(ctx, userID, http.MethodGet, "/me", nil, &profile, RequestOptions{Source: SourcePolling})
	switch {
	case err != nil:
		return Profile{}, err
	case profile.ID == "":
		return Profile{}, fmt.Errorf("%w: profile has no ID", errInvalidResponse)
	case profile.ID != userID:
		return Profile{}, fmt.Errorf("%w: profile belongs to another account", errInvalidResponse)
	}
	return profile, nil
}

// Do sends an authenticated Spotify Web API request. path is relative to /v1
// and starts with a slash. body is an optional JSON payload. dst is an optional
// JSON response destination. Empty successful responses are accepted.
func (c *Client) Do(ctx context.Context, userID, method, path string, body, dst any, opts RequestOptions) error {
	_, err := c.DoWithDispatch(ctx, userID, method, path, body, dst, opts)
	return err
}

// DoWithDispatch reports whether the Web API request reached the transport.
// OAuth refreshes are excluded. A dispatched write may still fail without
// reaching Spotify, so callers should treat unconfirmed writes conservatively.
func (c *Client) DoWithDispatch(ctx context.Context, userID, method, path string, body, dst any, opts RequestOptions) (dispatched bool, err error) {
	endpoint, err := apiURL(path)
	if err != nil {
		return false, err
	}
	access, err := c.requestAccessToken(ctx, userID, opts)
	if err != nil {
		return false, err
	}
	return c.do(ctx, access, method, endpoint, body, dst, opts)
}

func (c *Client) requestAccessToken(ctx context.Context, userID string, opts RequestOptions) (string, error) {
	if err := wait(ctx, opts.Slowdown); err != nil {
		return "", err
	}
	if block := c.queue.Block(); !block.Until.IsZero() {
		return "", &RateLimitedError{Until: block.Until, Kind: block.Kind}
	}
	if err := c.queue.checkBudget(ctx, opts.Source); err != nil {
		return "", err
	}
	return c.accessToken(ctx, userID, opts.Source)
}

func (c *Client) do(ctx context.Context, accessToken, method, endpoint string, body, dst any, opts RequestOptions) (bool, error) {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return false, fmt.Errorf("encode Spotify request: %w", err)
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return false, fmt.Errorf("create Spotify request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	result := c.queue.submit(req, opts, false)
	if result.err != nil {
		return result.dispatched, result.err
	}
	res := result.res
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return true, &HTTPError{StatusCode: res.StatusCode, Reason: errorReason(res.Body)}
	}
	if dst == nil {
		return true, nil
	}
	payload, err := io.ReadAll(res.Body)
	if err != nil {
		return true, err
	}
	if len(payload) == 0 {
		return true, nil
	}
	if err := json.Unmarshal(payload, dst); err != nil {
		return true, fmt.Errorf("%w: %w", errInvalidResponse, err)
	}
	return true, nil
}

func apiURL(path string) (string, error) {
	parsed, err := url.ParseRequestURI(path)
	if err != nil || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || parsed.IsAbs() {
		return "", errors.New("Spotify request path must be relative to /v1")
	}
	return apiBase + path, nil
}

func (c *Client) accessToken(ctx context.Context, userID string, source Source) (string, error) {
	current, err := c.readOrRefresh(ctx, userID, source)
	if err != nil {
		return "", err
	}
	if current.ReauthRequired {
		return "", ErrReauthRequired
	}
	return current.AccessToken, nil
}

func (c *Client) readOrRefresh(ctx context.Context, userID string, source Source) (Credentials, error) {
	unlock, err := c.lockUser(ctx, userID)
	if err != nil {
		return Credentials{}, err
	}
	current, err := c.loadCredentials(ctx, userID)
	if err != nil {
		unlock()
		return Credentials{}, err
	}
	if current.ReauthRequired || (current.AccessToken != "" && !current.ExpiresAt.Before(time.Now().Add(tokenRefreshLead))) {
		unlock()
		return current, nil
	}
	if err := ctx.Err(); err != nil {
		unlock()
		return Credentials{}, err
	}

	type update struct {
		credentials Credentials
		err         error
	}
	done := make(chan update, 1)
	// Keep the per-user gate until the refresh outcome is saved, even when
	// the initiating request has already returned on cancellation.
	go func() {
		defer unlock()
		next, err := c.updateCredentials(ctx, userID, current, source)
		done <- update{credentials: next, err: err}
	}()
	select {
	case result := <-done:
		return result.credentials, result.err
	case <-ctx.Done():
		return Credentials{}, ctx.Err()
	}
}

func (c *Client) loadCredentials(ctx context.Context, userID string) (Credentials, error) {
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	current, err := c.store.LoadCredentials(ctx, userID)
	if err != nil {
		return Credentials{}, fmt.Errorf("load Spotify credentials: %w", err)
	}
	return current, nil
}

func (c *Client) updateCredentials(ctx context.Context, userID string, current Credentials, source Source) (Credentials, error) {
	refresh, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
	defer cancel()

	next := Credentials{ReauthRequired: true}
	if current.RefreshToken != "" {
		config := c.oauth
		config.Endpoint.AuthStyle = oauth2.AuthStyleInHeader
		token, err := config.TokenSource(c.oauthContext(refresh, source), &oauth2.Token{
			RefreshToken: current.RefreshToken,
		}).Token()
		switch {
		case err == nil:
			next = credentialsFrom(token)
		default:
			if err = oauthError(err); !errors.Is(err, errInvalidGrant) {
				return Credentials{}, err
			}
		}
	}

	// Saving gets its own deadline if Spotify answered near the refresh deadline.
	save, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	saved, err := c.store.CompareAndSwapCredentials(save, userID, current, next)
	cancelSave()
	if err != nil {
		return Credentials{}, fmt.Errorf("save Spotify credentials: %w", err)
	}
	if saved {
		return next, nil
	}

	// A concurrent login or refresh owns this row now. Reload once and accept
	// a still-valid access token even if it is inside the usual refresh lead.
	latest, err := c.loadCredentials(ctx, userID)
	if err != nil {
		return Credentials{}, err
	}
	if latest.ReauthRequired || (latest.AccessToken != "" && latest.ExpiresAt.After(time.Now())) {
		return latest, nil
	}
	return Credentials{}, ErrCredentialsChanged
}

func credentialsFrom(token *oauth2.Token) Credentials {
	return Credentials{
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken, // oauth2 retains the old refresh token when omitted.
		ExpiresAt:    token.Expiry.UTC(),
	}
}

func (c *Client) lockUser(ctx context.Context, userID string) (func(), error) {
	c.mu.Lock()
	gate := c.gates[userID]
	if gate == nil {
		if len(c.gates) == 0 {
			c.drained = make(chan struct{})
		}
		gate = &userGate{busy: make(chan struct{}, 1)}
		c.gates[userID] = gate
	}
	gate.refs++
	c.mu.Unlock()

	releaseRef := func() {
		c.mu.Lock()
		gate.refs--
		if gate.refs == 0 {
			delete(c.gates, userID)
			if len(c.gates) == 0 {
				close(c.drained)
				c.drained = nil
			}
		}
		c.mu.Unlock()
	}
	select {
	case gate.busy <- struct{}{}:
		return func() {
			<-gate.busy
			releaseRef()
		}, nil
	case <-ctx.Done():
		releaseRef()
		return nil, ctx.Err()
	}
}

type tokenTransport struct {
	queue  *Queue
	source Source
}

func (t tokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.queue.do(req, RequestOptions{Source: t.source, RedactRateLimitDetails: true}, true)
}

func (c *Client) oauthContext(ctx context.Context, source Source) context.Context {
	client := &http.Client{
		Transport: tokenTransport{queue: c.queue, source: source},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return context.WithValue(ctx, oauth2.HTTPClient, client)
}

func oauthError(err error) error {
	var retrieve *oauth2.RetrieveError
	if errors.As(err, &retrieve) {
		if retrieve.Response.StatusCode == http.StatusBadRequest && retrieve.ErrorCode == "invalid_grant" {
			return errInvalidGrant
		}
		return &HTTPError{StatusCode: retrieve.Response.StatusCode}
	}
	var request *url.Error
	if errors.As(err, &request) {
		return request.Err
	}
	// The package can include a malformed token response verbatim in its errors.
	return errors.New("could not decode Spotify token response")
}
