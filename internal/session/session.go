package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"time"
)

const (
	tokenSize = 32
	lifetime  = 30 * 24 * time.Hour
)

// Store persists token digests. SessionUserID returns (0, nil) for missing,
// expired or revoked sessions, including those belonging to deleted accounts.
type Store interface {
	InsertSession(ctx context.Context, digest [32]byte, userID int64, expires time.Time) error
	SessionUserID(ctx context.Context, digest [32]byte, now time.Time) (int64, error)
	DeleteSession(ctx context.Context, digest [32]byte) error
}

type Manager struct {
	store  Store
	secure bool
}

func NewManager(store Store, secure bool) *Manager {
	return &Manager{store: store, secure: secure}
}

func (m *Manager) Issue(ctx context.Context, userID int64, now time.Time) (*http.Cookie, error) {
	var token [tokenSize]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, err
	}
	expires := now.Add(lifetime)
	if err := m.store.InsertSession(ctx, sha256.Sum256(token[:]), userID, expires); err != nil {
		return nil, err
	}
	cookie := m.cookie(base64.RawURLEncoding.EncodeToString(token[:]))
	cookie.MaxAge = int(lifetime / time.Second)
	cookie.Expires = expires.UTC()
	return cookie, nil
}

func (m *Manager) UserID(ctx context.Context, r *http.Request, now time.Time) (int64, error) {
	digest, ok := m.requestDigest(r)
	if !ok {
		return 0, nil
	}
	return m.store.SessionUserID(ctx, digest, now)
}

func (m *Manager) Revoke(ctx context.Context, r *http.Request) (*http.Cookie, error) {
	if digest, ok := m.requestDigest(r); ok {
		if err := m.store.DeleteSession(ctx, digest); err != nil {
			return nil, err
		}
	}
	return m.ClearCookie(), nil
}

func (m *Manager) HasCookie(r *http.Request) bool {
	_, err := r.Cookie(m.cookieName())
	return err == nil
}

func (m *Manager) ClearCookie() *http.Cookie {
	cookie := m.cookie("")
	cookie.MaxAge = -1
	cookie.Expires = time.Unix(1, 0).UTC()
	return cookie
}

func (m *Manager) cookie(value string) *http.Cookie {
	return &http.Cookie{
		Name: m.cookieName(), Value: value, Path: "/", HttpOnly: true,
		Secure: m.secure, SameSite: http.SameSiteLaxMode,
	}
}

func (m *Manager) cookieName() string {
	if m.secure {
		return "__Host-yourspotify_session"
	}
	return "yourspotify_session"
}

func (m *Manager) requestDigest(r *http.Request) ([32]byte, bool) {
	cookie, err := r.Cookie(m.cookieName())
	if err != nil || len(cookie.Value) != base64.RawURLEncoding.EncodedLen(tokenSize) {
		return [32]byte{}, false
	}
	var token [tokenSize]byte
	if _, err := base64.RawURLEncoding.Decode(token[:], []byte(cookie.Value)); err != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256(token[:]), true
}
