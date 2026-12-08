package oauthflow

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Kirari04/your_spotify/internal/session"
)

const stateLifetime = 10 * time.Minute

var ErrRegistrationsClosed = errors.New("registrations are closed")

// Account holds the Spotify profile and the credentials returned by an exchange.
type Account struct {
	SpotifyID    string
	DisplayName  string
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

type Provider interface {
	AuthorizationURL(state string) string
	ExchangeAccount(ctx context.Context, code string) (Account, error)
}

type Accounts interface {
	SaveSpotifyLogin(ctx context.Context, account Account) (int64, error)
}

type Flow struct {
	provider Provider
	accounts Accounts
	sessions *session.Manager
	secure   bool
	logger   *slog.Logger
}

func New(provider Provider, accounts Accounts, sessions *session.Manager, secure bool, logger *slog.Logger) *Flow {
	if logger == nil {
		logger = slog.Default()
	}
	return &Flow{provider: provider, accounts: accounts, sessions: sessions, secure: secure, logger: logger}
}

func (f *Flow) Start(w http.ResponseWriter, r *http.Request) {
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		http.Error(w, "could not start login", http.StatusInternalServerError)
		return
	}
	state := base64.RawURLEncoding.EncodeToString(random[:])
	cookie := f.stateCookie(state)
	cookie.MaxAge = int(stateLifetime / time.Second)
	w.Header().Set("Cache-Control", "no-store")
	http.SetCookie(w, cookie)
	http.Redirect(w, r, f.provider.AuthorizationURL(state), http.StatusFound)
}

func (f *Flow) Callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	cookie := f.stateCookie("")
	cookie.MaxAge = -1
	cookie.Expires = time.Unix(1, 0).UTC()
	http.SetCookie(w, cookie)

	query := r.URL.Query()
	state, code := query.Get("state"), query.Get("code")
	saved, err := r.Cookie(cookie.Name)
	if err != nil || len(state) != base64.RawURLEncoding.EncodedLen(32) ||
		subtle.ConstantTimeCompare([]byte(state), []byte(saved.Value)) != 1 || code == "" {
		f.failed(w, r, "login_failed")
		return
	}
	account, err := f.provider.ExchangeAccount(r.Context(), code)
	if err != nil {
		// Provider response bodies can contain OAuth credentials and are kept out of logs.
		f.logger.WarnContext(r.Context(), "Spotify account exchange failed")
		f.failed(w, r, "login_failed")
		return
	}
	if account.SpotifyID == "" || account.AccessToken == "" {
		f.failed(w, r, "login_failed")
		return
	}
	userID, err := f.accounts.SaveSpotifyLogin(r.Context(), account)
	if errors.Is(err, ErrRegistrationsClosed) {
		http.Redirect(w, r, "/registrations-disabled", http.StatusSeeOther)
		return
	}
	if err != nil {
		f.logger.ErrorContext(r.Context(), "could not save Spotify login")
		f.failed(w, r, "login_failed")
		return
	}

	// Rotate the browser session on login, including when switching accounts.
	if _, err := f.sessions.Revoke(r.Context(), r); err != nil {
		f.logger.ErrorContext(r.Context(), "could not revoke previous browser session")
		f.failed(w, r, "login_failed")
		return
	}
	browserCookie, err := f.sessions.Issue(r.Context(), userID, time.Now())
	if err != nil {
		f.logger.ErrorContext(r.Context(), "could not issue browser session")
		f.failed(w, r, "login_failed")
		return
	}
	http.SetCookie(w, browserCookie)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (f *Flow) stateCookie(value string) *http.Cookie {
	name := "yourspotify_oauth"
	if f.secure {
		name = "__Host-yourspotify_oauth"
	}
	return &http.Cookie{
		Name: name, Value: value, Path: "/", Secure: f.secure,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
}

func (f *Flow) failed(w http.ResponseWriter, r *http.Request, reason string) {
	http.Redirect(w, r, "/login?error="+reason, http.StatusSeeOther)
}
