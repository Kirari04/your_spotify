package application

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/oauthflow"
	"github.com/Kirari04/your_spotify/internal/session"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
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
		RefreshToken: "fixture-refresh", ExpiresAt: now.Add(time.Hour),
	}
	id, err := repo.SaveSpotifyLogin(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	user, err := repo.SessionUser(ctx, id)
	if err != nil || !user.Admin || user.Timezone != "Europe/Helsinki" || user.WeekStartsOn != 1 {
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
	if err != nil || user.SpotifyReauthRequired {
		t.Fatalf("repeat login did not clear reauth: %+v, error %v", user, err)
	}

	sessions := session.NewManager(repo, false)
	cookie, err := sessions.Issue(ctx, id, now)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.AddCookie(cookie)
	if actual, err := sessions.UserID(ctx, request, now); err != nil || actual != id {
		t.Fatalf("session owner = %d, error %v", actual, err)
	}
	if actual, err := sessions.UserID(ctx, request, cookie.Expires); err != nil || actual != 0 {
		t.Fatalf("expired session owner = %d, error %v", actual, err)
	}
	if _, err := sessions.Revoke(ctx, request); err != nil {
		t.Fatal(err)
	}
	if actual, err := sessions.UserID(ctx, request, now); err != nil || actual != 0 {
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
