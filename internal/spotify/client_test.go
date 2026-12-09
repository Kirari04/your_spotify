package spotify

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type credentialMemory struct {
	mu          sync.Mutex
	credentials Credentials
	saves       int
}

func (m *credentialMemory) LoadCredentials(context.Context, string) (Credentials, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.credentials, nil
}

func (m *credentialMemory) CompareAndSwapCredentials(_ context.Context, _ string, previous, next Credentials) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.credentials != previous {
		return false, nil
	}
	m.credentials = next
	m.saves++
	return true, nil
}

func testClient(q *Queue, store CredentialsStore) *Client {
	return NewClient(q, store, OAuthConfig{
		ClientID:     "fake-id",
		ClientSecret: "fake-secret",
		RedirectURL:  "https://self-hosted.example/oauth/spotify/callback",
	})
}

func TestOAuthExchangeAndProfileUseQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &requestMemory{}
		q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case "https://accounts.spotify.com/api/token":
				if err := req.ParseForm(); err != nil {
					t.Error(err)
				}
				if req.Method != http.MethodPost || req.URL.RawQuery != "" ||
					req.PostForm.Get("grant_type") != "authorization_code" || req.PostForm.Get("code") != "fake-code" ||
					req.PostForm.Get("client_id") != "fake-id" || req.PostForm.Get("client_secret") != "fake-secret" ||
					req.PostForm.Get("redirect_uri") != "https://self-hosted.example/oauth/spotify/callback" {
					t.Errorf("unexpected token exchange form: %v", req.PostForm)
				}
				return jsonResponse(200, `{"access_token":"fake-access","refresh_token":"fake-refresh","expires_in":3600}`), nil
			case apiBase + "/me":
				if req.Header.Get("Authorization") != "Bearer fake-access" {
					t.Error("profile request did not use exchanged token")
				}
				return jsonResponse(200, `{"id":"account","display_name":"Listener","images":[{"url":"https://i.scdn.co/image/small","width":64,"height":64},{"url":"https://i.scdn.co/image/large","width":300,"height":300}]}`), nil
			default:
				return nil, errors.New("unexpected request URL")
			}
		}, DefaultMinDelay)
		client := testClient(q, &credentialMemory{})
		authorize, state, err := client.AuthorizationURL()
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := url.Parse(authorize)
		if err != nil {
			t.Fatal(err)
		}
		scopes := strings.Fields(parsed.Query().Get("scope"))
		if parsed.Host != "accounts.spotify.com" || parsed.Query().Get("state") != state ||
			len(state) < 32 || !slices.Contains(scopes, "user-read-recently-played") ||
			!slices.Contains(scopes, "playlist-read-private") || !slices.Contains(scopes, "user-read-playback-state") {
			t.Fatalf("authorization URL = %s", authorize)
		}
		if _, err := client.ExchangeCode(t.Context(), "fake-code", "wrong", state); !errors.Is(err, ErrInvalidState) || len(store.events) != 0 {
			t.Fatalf("mismatched state: %v", err)
		}
		start := time.Now().UTC()
		creds, err := client.ExchangeCode(t.Context(), "fake-code", state, state)
		if err != nil || creds.AccessToken != "fake-access" || creds.RefreshToken != "fake-refresh" || !creds.ExpiresAt.Equal(start.Add(time.Hour)) {
			t.Fatalf("exchange error %v, expiry %v", err, creds.ExpiresAt)
		}
		profile, err := client.Profile(t.Context(), creds.AccessToken)
		images := []Image{{URL: "https://i.scdn.co/image/small", Width: 64, Height: 64}, {URL: "https://i.scdn.co/image/large", Width: 300, Height: 300}}
		if err != nil || profile.ID != "account" || profile.DisplayName != "Listener" || !slices.Equal(profile.Images, images) {
			t.Fatalf("profile = %+v, error %v", profile, err)
		}
		if len(store.events) != 2 || store.events[0].Source != SourceAuth || store.events[1].Source != SourceOther ||
			!store.events[1].SentAt.Equal(start.Add(DefaultMinDelay)) {
			t.Fatalf("events = %+v", store.events)
		}
	})
}

func TestConcurrentRefreshPreservesRotatedAndOmittedTokens(t *testing.T) {
	for _, responseToken := range []string{"rotated", ""} {
		t.Run(responseToken, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &requestMemory{}
				credentials := &credentialMemory{credentials: Credentials{RefreshToken: "original"}}
				q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
					if req.URL.Host == "accounts.spotify.com" {
						if err := req.ParseForm(); err != nil {
							t.Error(err)
						}
						user, password, ok := req.BasicAuth()
						if !ok || user != "fake-id" || password != "fake-secret" ||
							req.PostForm.Get("refresh_token") != "original" {
							t.Error("missing refresh grant")
						}
						return jsonResponse(200, `{"access_token":"refreshed","expires_in":3600,"refresh_token":"`+responseToken+`"}`), nil
					}
					if req.Header.Get("Authorization") != "Bearer refreshed" {
						t.Error("expected refreshed bearer token")
					}
					return jsonResponse(204, ""), nil
				}, DefaultMinDelay)
				client := testClient(q, credentials)
				done := make(chan error, 2)
				for range 2 {
					go func() {
						done <- client.Do(t.Context(), "user", http.MethodGet, "/me", nil, nil, RequestOptions{Source: SourcePolling})
					}()
				}
				for range 2 {
					if err := <-done; err != nil {
						t.Fatal(err)
					}
				}
				want := responseToken
				if want == "" {
					want = "original"
				}
				if credentials.credentials.RefreshToken != want || credentials.saves != 1 || len(store.events) != 3 ||
					store.events[0].Source != SourceAuth || store.events[1].Source != SourcePolling {
					t.Fatalf("got %d saves and events %+v", credentials.saves, store.events)
				}
			})
		})
	}
}

func TestRefreshFlagsOnlyPermanentFailures(t *testing.T) {
	cases := []struct {
		name         string
		refreshToken string
		status       int
		body         string
		reauth       bool
	}{
		{name: "missing", reauth: true},
		{"invalid grant", "old", 400, `{"error":"invalid_grant"}`, true},
		{"invalid client", "old", 400, `{"error":"invalid_client"}`, false},
		{"upstream unavailable", "old", 503, "Gateway", false},
		{"rate limit", "old", 429, `{"reason":"QUOTA_EXCEEDED"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &requestMemory{}
				current := Credentials{AccessToken: "old-access", ExpiresAt: time.Now().Add(time.Minute), RefreshToken: tc.refreshToken}
				credentials := &credentialMemory{credentials: current}
				q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
					if req.URL.Host != "accounts.spotify.com" || tc.refreshToken == "" {
						t.Error("unexpected outbound request")
					}
					return jsonResponse(tc.status, tc.body), nil
				}, 0)
				client := testClient(q, credentials)
				err := client.Do(t.Context(), "user", http.MethodGet, "/me", nil, nil, RequestOptions{})
				if err == nil || errors.Is(err, ErrReauthRequired) != tc.reauth {
					t.Fatalf("got error %v, want reauth %v", err, tc.reauth)
				}
				want := current
				if tc.reauth {
					want = Credentials{ReauthRequired: true}
				}
				if credentials.credentials != want {
					t.Fatalf("unexpected stored credential state, reauth = %v", credentials.credentials.ReauthRequired)
				}
				if tc.status == 429 {
					var rate *RateLimitedError
					if !errors.As(err, &rate) {
						t.Fatalf("token transport swallowed rate limit: %v", err)
					}
				}
			})
		})
	}
}

func TestBrowserLoginWinsAgainstInFlightRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &requestMemory{}
		credentials := &credentialMemory{credentials: Credentials{RefreshToken: "outdated"}}
		refreshing := make(chan struct{})
		refreshed := make(chan struct{})
		q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "accounts.spotify.com" {
				close(refreshing)
				<-refreshed
				return jsonResponse(400, `{"error":"invalid_grant"}`), nil
			}
			if req.Header.Get("Authorization") != "Bearer logged-in" {
				t.Error("request did not use newly logged in credentials")
			}
			return jsonResponse(204, ""), nil
		}, 0)
		client := testClient(q, credentials)
		done := make(chan error, 1)
		go func() {
			done <- client.Do(t.Context(), "user", http.MethodGet, "/me", nil, nil, RequestOptions{})
		}()
		<-refreshing
		newLogin := Credentials{AccessToken: "logged-in", RefreshToken: "new", ExpiresAt: time.Now().Add(time.Minute)}
		credentials.mu.Lock()
		credentials.credentials = newLogin
		credentials.mu.Unlock()
		close(refreshed)
		if err := <-done; err != nil || credentials.credentials != newLogin || credentials.saves != 0 {
			t.Fatalf("login/refresh conflict returned %v with %d overwrites", err, credentials.saves)
		}
	})
}

type conflictingCredentials struct {
	loads int
	saves int
}

func (s *conflictingCredentials) LoadCredentials(context.Context, string) (Credentials, error) {
	s.loads++
	return Credentials{RefreshToken: "original"}, nil
}

func (s *conflictingCredentials) CompareAndSwapCredentials(context.Context, string, Credentials, Credentials) (bool, error) {
	s.saves++
	return false, nil
}

func TestRefreshStopsAfterConflictWithUnusableCredentials(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		store := &requestMemory{}
		credentials := &conflictingCredentials{}
		q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
			if req.URL.Host != "accounts.spotify.com" {
				t.Error("sent a Web API request with unsaved credentials")
			}
			return jsonResponse(200, `{"access_token":"fresh","refresh_token":"rotated","expires_in":3600}`), nil
		}, DefaultMinDelay)
		client := testClient(q, credentials)
		ctx, cancel := context.WithTimeout(t.Context(), refreshTimeout)
		defer cancel()
		poller := NewPoller(client, &pollMemory{}, false, nil)
		_, err := poller.fetch(ctx, "user")
		if !errors.Is(err, ErrCredentialsChanged) || credentials.loads != 2 || credentials.saves != 1 ||
			len(store.events) != 1 || time.Since(start) != 0 {
			t.Fatalf("conflict returned %v after %v with %d reads, %d saves and %d requests",
				err, time.Since(start), credentials.loads, credentials.saves, len(store.events))
		}
	})
}

type delayedCredentialSave struct {
	credentialMemory
	saving, release chan struct{}
}

func (s *delayedCredentialSave) CompareAndSwapCredentials(ctx context.Context, userID string, previous, next Credentials) (bool, error) {
	close(s.saving)
	select {
	case <-s.release:
		return s.credentialMemory.CompareAndSwapCredentials(ctx, userID, previous, next)
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func TestClientDrainWaitsForCanceledCallersRotatedRefreshToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &requestMemory{}
		credentials := &delayedCredentialSave{
			credentialMemory: credentialMemory{credentials: Credentials{RefreshToken: "original"}},
			saving:           make(chan struct{}), release: make(chan struct{}),
		}
		refreshing := make(chan struct{})
		refreshed := make(chan struct{})
		q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
			if req.URL.Host != "accounts.spotify.com" {
				return nil, errors.New("unexpected Web API request after caller cancellation")
			}
			close(refreshing)
			<-refreshed
			if err := req.Context().Err(); err != nil {
				return nil, err
			}
			return jsonResponse(200, `{"access_token":"fresh","refresh_token":"rotated","expires_in":3600}`), nil
		}, 0)
		client := testClient(q, credentials)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- client.Do(ctx, "user", http.MethodGet, "/me", nil, nil, RequestOptions{})
		}()
		<-refreshing
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled caller returned %v", err)
		}
		drainCtx, cancelDrain := context.WithTimeout(t.Context(), time.Second)
		defer cancelDrain()
		if err := client.Drain(drainCtx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("drain returned %v while Spotify still held the response", err)
		}
		close(refreshed)
		<-credentials.saving
		drained := make(chan error, 1)
		go func() { drained <- client.Drain(t.Context()) }()
		synctest.Wait()
		select {
		case err := <-drained:
			t.Fatalf("drain returned %v before saving the rotated token", err)
		default:
		}
		close(credentials.release)
		if err := <-drained; err != nil {
			t.Fatal(err)
		}
		saved, err := credentials.LoadCredentials(t.Context(), "user")
		if err != nil || len(store.events) != 1 || credentials.saves != 1 ||
			saved.RefreshToken != "rotated" || saved.AccessToken != "fresh" {
			t.Fatalf("drain retained rotated credentials = %t, counted attempts = %d, saves = %d, error = %v",
				saved.RefreshToken == "rotated" && saved.AccessToken == "fresh", len(store.events), credentials.saves, err)
		}
	})
}
