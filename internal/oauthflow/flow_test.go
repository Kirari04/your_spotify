package oauthflow

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/session"
)

type testProvider struct{ exchanges int }

func (*testProvider) AuthorizationURL() (string, string, error) {
	const state = "fixture-state"
	return "https://spotify.example.test/authorize?state=" + url.QueryEscape(state), state, nil
}

func (p *testProvider) ExchangeAccount(_ context.Context, _, _, _ string) (Account, error) {
	p.exchanges++
	return Account{SpotifyID: "listener", AccessToken: "fixture-access"}, nil
}

type testAccounts struct{ closed bool }

func (a *testAccounts) SaveSpotifyLogin(_ context.Context, _ Account) (int64, error) {
	if a.closed {
		return 0, ErrRegistrationsClosed
	}
	return 12, nil
}

type testSessions map[[32]byte]int64

func (s testSessions) InsertSession(_ context.Context, digest [32]byte, userID int64, _ time.Time) error {
	s[digest] = userID
	return nil
}

func (s testSessions) SessionUserID(_ context.Context, digest [32]byte, _ time.Time) (int64, error) {
	return s[digest], nil
}

func (s testSessions) DeleteSession(_ context.Context, digest [32]byte) error {
	delete(s, digest)
	return nil
}

func TestCallbackRequiresStateAndRotatesBrowserSession(t *testing.T) {
	provider := &testProvider{}
	accounts := &testAccounts{}
	sessions := session.NewManager(make(testSessions), true)
	flow := New(provider, accounts, sessions, true, nil)

	start := httptest.NewRecorder()
	flow.Start(start, httptest.NewRequest(http.MethodGet, "/oauth/spotify", nil))
	result := start.Result()
	_ = result.Body.Close()
	cookies := result.Cookies()
	if result.StatusCode != http.StatusFound || len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatalf("login did not issue a protected state cookie: %d %v", result.StatusCode, cookies)
	}
	state := cookies[0]
	location, err := url.Parse(result.Header.Get("Location"))
	if err != nil || location.Query().Get("state") != state.Value {
		t.Fatal("OAuth redirect did not use the generated state")
	}

	prior, err := sessions.Issue(t.Context(), 11, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	call := func(value string) *http.Response {
		request := httptest.NewRequest(http.MethodGet, "/oauth/spotify/callback?code=fixture&state="+url.QueryEscape(value), nil)
		request.AddCookie(state)
		request.AddCookie(prior)
		response := httptest.NewRecorder()
		flow.Callback(response, request)
		result := response.Result()
		_ = result.Body.Close()
		return result
	}
	if result := call("incorrect"); result.Header.Get("Location") != "/login?error=login_failed" || provider.exchanges != 0 {
		t.Fatal("invalid OAuth state reached the provider")
	}
	accounts.closed = true
	if result := call(state.Value); result.Header.Get("Location") != "/registrations-disabled" || provider.exchanges != 1 {
		t.Fatal("closed registrations did not prevent login")
	}
	accounts.closed = false
	result = call(state.Value)
	newCookies := result.Cookies()
	if result.Header.Get("Location") != "/" || len(newCookies) != 2 || newCookies[0].MaxAge != -1 {
		t.Fatalf("valid callback did not clear state and issue a session: %v", result.Header)
	}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.AddCookie(newCookies[1])
	if user, err := sessions.UserID(t.Context(), request, time.Now()); err != nil || user != 12 {
		t.Fatalf("new browser session resolved to %d, error %v", user, err)
	}
	request = httptest.NewRequest(http.MethodGet, "/", nil)
	request.AddCookie(prior)
	if user, err := sessions.UserID(t.Context(), request, time.Now()); err != nil || user != 0 {
		t.Fatalf("prior session remained active for user %d, error %v", user, err)
	}
}
