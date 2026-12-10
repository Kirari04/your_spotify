package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Kirari04/your_spotify/internal/httpserver"
	"github.com/Kirari04/your_spotify/internal/localauth"
	"github.com/Kirari04/your_spotify/internal/oauthflow"
	"github.com/Kirari04/your_spotify/internal/session"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

// A fresh browser signs in with a local password and reads stored statistics
// while Spotify blocks the server, for a member and an admin. An admin reset
// link then works once and signs the member out everywhere.
func TestLocalSignInWhileSpotifyIsBlocked(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	blockedUntil := time.Now().Add(12 * time.Hour).Truncate(time.Millisecond)
	var admin, member int64
	err = db.Write(ctx, func(tx *storage.Tx) error {
		if err := tx.PutSpotifyBlock(ctx, storedb.PutSpotifyBlockParams{Kind: "ban", UntilMS: blockedUntil.UnixMilli()}); err != nil {
			return err
		}
		track, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "stored-song", Name: "Stored song", DurationMS: 180000})
		if err != nil {
			return err
		}
		artist, err := tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: "stored-artist", Name: "Stored artist"})
		if err != nil {
			return err
		}
		for _, name := range []string{"Owner", "Member"} {
			user, err := tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: strings.ToLower(name), DisplayName: name, Admin: name == "Owner"})
			if err != nil {
				return err
			}
			if name == "Owner" {
				admin = user.ID
			} else {
				member = user.ID
			}
			if _, err := tx.InsertListen(ctx, storage.ListenInput{
				UserID: user.ID, OriginalTrackID: track.ID, PrimaryArtistID: sql.NullInt64{Int64: artist.ID, Valid: true},
				ArtistIDs: []int64{artist.ID}, PlayedAt: time.Now().Add(-time.Hour),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Any Spotify request fails the test: sign-in and stored stats must not need one.
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Errorf("unexpected Spotify request to %s", r.URL)
		return nil, fmt.Errorf("unexpected Spotify request")
	})
	persistence := spotifydb.New(db)
	queue, err := spotify.NewQueue(ctx, persistence, transport, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := spotify.NewClient(queue, persistence, spotify.OAuthConfig{
		ClientID: "fixture-public", ClientSecret: "fixture-secret", RedirectURL: "https://stats.example.test/oauth/spotify/callback",
	})
	defer func() {
		wait, release := context.WithTimeout(context.Background(), time.Second)
		defer release()
		if err := client.Drain(wait); err != nil {
			t.Errorf("drain test client: %v", err)
		}
	}()
	repo := repository{db: db, timezone: "UTC"}
	sessions := session.NewManager(repo, true)
	flow := oauthflow.New(loginProvider{client}, repo, sessions, true, nil)
	publicURL, _ := url.Parse("https://stats.example.test")
	serverConfig := httpserver.Config{
		PublicURL: publicURL, Repository: repo, Sessions: sessions,
		OAuthStart: http.HandlerFunc(flow.Start), OAuthReturn: http.HandlerFunc(flow.Callback),
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<title>YourSpotify</title>")}},
		Logger: slog.Default(),
	}
	local := localauth.New(db)
	configureRPC(&serverConfig, db, local, time.UTC, client, nil, nil, nil)
	handler, err := httpserver.New(serverConfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := local.OperatorReset(ctx, admin, "owner", "owner password"); err != nil {
		t.Fatal(err)
	}
	if _, err := local.OperatorReset(ctx, member, "member", "member password"); err != nil {
		t.Fatal(err)
	}

	call := func(method, body string, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/api/yourspotify.v1."+method, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Connect-Protocol-Version", "1")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		if cookie != nil {
			request.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	signIn := func(username, password string) (*httptest.ResponseRecorder, *http.Cookie) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"username": username, "password": password})
		response := call("SessionService/SignIn", string(body), nil, publicURL.String())
		for _, cookie := range response.Result().Cookies() {
			if cookie.Name == "__Host-yourspotify_session" && cookie.MaxAge > 0 {
				if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode {
					t.Fatalf("session cookie is missing protections: %+v", cookie)
				}
				return response, cookie
			}
		}
		return response, nil
	}

	if response := call("SessionService/SignIn", `{"username":"owner","password":"owner password"}`, nil, "https://attacker.test"); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin sign-in returned %d", response.Code)
	}
	if response, cookie := signIn("owner", "wrong password"); response.Code != http.StatusUnauthorized || cookie != nil {
		t.Fatalf("wrong password returned %d: %s", response.Code, response.Body)
	}

	cookies := map[string]*http.Cookie{}
	for _, username := range []string{"Owner", "member"} {
		response, cookie := signIn(username, strings.ToLower(username)+" password")
		if response.Code != http.StatusOK || cookie == nil {
			t.Fatalf("%s sign-in returned %d: %s", username, response.Code, response.Body)
		}
		cookies[strings.ToLower(username)] = cookie
		var current struct {
			User struct {
				DisplayName         string
				Admin               bool
				SpotifyBlockedUntil string
			}
		}
		response = call("SessionService/GetSession", "{}", cookie, "")
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &current) != nil {
			t.Fatalf("session returned %d: %s", response.Code, response.Body)
		}
		until, err := time.Parse(time.RFC3339Nano, current.User.SpotifyBlockedUntil)
		if err != nil || !until.Equal(blockedUntil) || current.User.Admin != (username == "Owner") {
			t.Fatalf("session for %s: %s", username, response.Body)
		}
		var overview struct{ Total struct{ Listens string } }
		response = call("StatisticsService/GetOverview", "{}", cookie, "")
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &overview) != nil || overview.Total.Listens != "1" {
			t.Fatalf("stored statistics for %s returned %d: %s", username, response.Code, response.Body)
		}
		if response := call("HistoryService/ListHistory", "{}", cookie, ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Stored song") {
			t.Fatalf("history for %s returned %d: %s", username, response.Code, response.Body)
		}
	}
	if response := call("AccountService/ListUsers", "{}", cookies["owner"], ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"localUsername":"member"`) {
		t.Fatalf("admin account list returned %d: %s", response.Code, response.Body)
	}

	// Reset the member's password with a single-use admin link.
	memberID := fmt.Sprintf(`{"id":"%d"}`, member)
	if response := call("AccountService/CreatePasswordResetLink", memberID, cookies["member"], ""); response.Code != http.StatusForbidden {
		t.Fatalf("member created a reset link: %d", response.Code)
	}
	var link struct{ URL string }
	response := call("AccountService/CreatePasswordResetLink", memberID, cookies["owner"], "")
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &link) != nil {
		t.Fatalf("reset link returned %d: %s", response.Code, response.Body)
	}
	resetURL, err := url.Parse(link.URL)
	if err != nil || !strings.HasPrefix(link.URL, "https://stats.example.test/reset-password#") {
		t.Fatalf("reset link %q", link.URL)
	}
	token := resetURL.Fragment
	if response := call("SessionService/GetPasswordReset", fmt.Sprintf(`{"token":%q}`, token), nil, ""); response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"username":"member"`) {
		t.Fatalf("reset details returned %d: %s", response.Code, response.Body)
	}
	resetBody := fmt.Sprintf(`{"token":%q,"password":"brand new password"}`, token)
	if response := call("SessionService/ResetPassword", resetBody, nil, "https://attacker.test"); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin reset returned %d", response.Code)
	}
	if response := call("SessionService/ResetPassword", resetBody, nil, publicURL.String()); response.Code != http.StatusOK {
		t.Fatalf("reset returned %d: %s", response.Code, response.Body)
	}
	if response := call("SessionService/ResetPassword", resetBody, nil, publicURL.String()); response.Code != http.StatusNotFound {
		t.Fatalf("reused reset link returned %d", response.Code)
	}
	if response := call("StatisticsService/GetOverview", "{}", cookies["member"], ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("revoked member session returned %d", response.Code)
	}
	if response := call("StatisticsService/GetOverview", "{}", cookies["owner"], ""); response.Code != http.StatusOK {
		t.Fatalf("the reset signed out another account: %d", response.Code)
	}
	if response, _ := signIn("member", "member password"); response.Code != http.StatusUnauthorized {
		t.Fatalf("old password returned %d", response.Code)
	}
	if response, cookie := signIn("member", "brand new password"); response.Code != http.StatusOK || cookie == nil {
		t.Fatalf("new password returned %d", response.Code)
	}
	if _, err := db.Read().GetSpotifyCredentials(ctx, member); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("local sign-in changed Spotify credentials: %v", err)
	}
}
