package application

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/httpserver"
	"github.com/Kirari04/your_spotify/internal/oauthflow"
	"github.com/Kirari04/your_spotify/internal/session"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestSpotifyLoginAndSQLiteSession(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), DatabaseName)
	db, err := storage.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := repository{db: db, timezone: "Europe/Helsinki"}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	account := oauthflow.Account{
		SpotifyID: "listener", DisplayName: "Listener", AccessToken: "fixture-access",
		RefreshToken: "fixture-refresh", ExpiresAt: now.Add(time.Hour), ImageURL: "https://i.scdn.co/image/listener",
	}
	id, err := repo.SaveSpotifyLogin(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	user, err := repo.SessionUser(ctx, id)
	if err != nil || !user.Admin || user.Timezone != "Europe/Helsinki" || user.WeekStartsOn != 1 ||
		user.ImageURL != account.ImageURL {
		t.Fatalf("initial user = %+v, error %v", user, err)
	}
	if err := db.Write(ctx, func(tx *storage.Tx) error {
		return tx.SetSpotifyReauthRequired(ctx, storedb.SetSpotifyReauthRequiredParams{ID: id, SpotifyReauthRequired: true})
	}); err != nil {
		t.Fatal(err)
	}
	account.AccessToken, account.RefreshToken = "rotated-access", ""
	if current, err := repo.SaveSpotifyLogin(ctx, account); err != nil || current != id {
		t.Fatalf("repeat login: user %d, error %v", current, err)
	}
	grant, err := db.Read().GetSpotifyCredentials(ctx, id)
	if err != nil || grant.RefreshToken.String != "fixture-refresh" || grant.AccessToken.String != "rotated-access" || grant.Revision != 2 {
		t.Fatalf("grant revision was not correctly updated: revision %d, error %v", grant.Revision, err)
	}
	user, err = repo.SessionUser(ctx, id)
	if err != nil || user.SpotifyReauthRequired || user.SpotifyAuthorizedAt.IsZero() ||
		user.SpotifyAuthorizedAt.UnixMilli() != grant.AuthorizedAtMS.Int64 {
		t.Fatalf("repeat login did not clear reauth: %+v, error %v", user, err)
	}

	// A repeat login stores the current picture, and a known-expired one is not sent.
	expired := "https://scontent.xx.fbcdn.net/v/1.jpg?oe=" + strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 16)
	account.ImageURL = expired
	if _, err := repo.SaveSpotifyLogin(ctx, account); err != nil {
		t.Fatal(err)
	}
	if stored, err := db.Read().GetUser(ctx, id); err != nil || stored.SpotifyImageURL != expired || !stored.SpotifyProfileCheckedAtMS.Valid {
		t.Fatalf("login did not store the profile picture: %+v, error %v", stored, err)
	}
	if user, err := repo.SessionUser(ctx, id); err != nil || user.ImageURL != "" {
		t.Fatalf("expired picture in session: %q, error %v", user.ImageURL, err)
	}
	account.ImageURL = "https://i.scdn.co/image/listener"
	account.AccessToken = "rotated-access"
	if _, err := repo.SaveSpotifyLogin(ctx, account); err != nil {
		t.Fatal(err)
	}
	// Each sign-in moves the authorization time the session reports.
	if user, err = repo.SessionUser(ctx, id); err != nil || user.ImageURL != account.ImageURL {
		t.Fatalf("current picture in session: %q, error %v", user.ImageURL, err)
	}

	sessions := session.NewManager(repo, false)
	issuedAt := time.Now()
	cookie, err := sessions.Issue(ctx, id, issuedAt)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.AddCookie(cookie)
	if actual, err := sessions.UserID(ctx, request, issuedAt); err != nil || actual != id {
		t.Fatalf("session owner = %d, error %v", actual, err)
	}
	for _, oauthAvailable := range []bool{false, true} {
		config := httpserver.Config{
			PublicURL:  &url.URL{Scheme: "http", Host: "stats.example"},
			Repository: repo, Sessions: sessions,
			Assets: fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
		}
		if oauthAvailable {
			config.OAuthStart = http.NotFoundHandler()
			config.OAuthReturn = http.NotFoundHandler()
		}
		handler, err := httpserver.New(config)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/yourspotify.v1.SessionService/GetSession", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")
		req.AddCookie(cookie)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		out := &v1.GetSessionResponse{}
		if err := protojson.Unmarshal(response.Body.Bytes(), out); err != nil {
			t.Fatalf("session response: %d %v", response.Code, err)
		}
		if response.Code != http.StatusOK || out.User.GetSpotifyOauthAvailable() != oauthAvailable ||
			out.User.GetImageUrl() != account.ImageURL ||
			!out.User.GetSpotifyAuthorizedAt().AsTime().Equal(user.SpotifyAuthorizedAt) ||
			strings.Contains(response.Body.String(), "fixture-refresh") || strings.Contains(response.Body.String(), "rotated-access") {
			t.Fatalf("unexpected authorization metadata in session: %d %v", response.Code, out)
		}
	}
	if actual, err := sessions.UserID(ctx, request, cookie.Expires); err != nil || actual != 0 {
		t.Fatalf("expired session owner = %d, error %v", actual, err)
	}
	if _, err := sessions.Revoke(ctx, request); err != nil {
		t.Fatal(err)
	}
	if actual, err := sessions.UserID(ctx, request, issuedAt); err != nil || actual != 0 {
		t.Fatalf("revoked session owner = %d, error %v", actual, err)
	}
}

func TestClosedRegistrationDoesNotCreateUser(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Write(ctx, func(tx *storage.Tx) error {
		return tx.PutInstanceSettings(ctx, storedb.PutInstanceSettingsParams{SpotifyDailyBudget: 4500})
	}); err != nil {
		t.Fatal(err)
	}
	repo := repository{db: db}
	_, err = repo.SaveSpotifyLogin(ctx, oauthflow.Account{SpotifyID: "new-listener"})
	if !errors.Is(err, oauthflow.ErrRegistrationsClosed) {
		t.Fatalf("closed registration returned %v", err)
	}
	if count, err := db.Read().CountUsers(ctx); err != nil || count != 0 {
		t.Fatalf("user count after rejected login = %d, error %v", count, err)
	}
}
