package application

import (
	"database/sql"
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
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestSpotifyTrackingSurvivesSignIn(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo, store := repository{db: db}, spotifydb.New(db)
	account := oauthflow.Account{
		SpotifyID: "listener", DisplayName: "Listener", AccessToken: "fixture-access", RefreshToken: "fixture-refresh",
	}
	id, err := repo.SaveSpotifyLogin(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	checkAt := func(start, end time.Time) {
		t.Helper()
		if err := store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
			return tx.RecordTrackingCheck(ctx, account.SpotifyID, start, end)
		}); err != nil {
			t.Fatal(err)
		}
	}
	status := func() (storedb.SpotifyTracking, []storedb.SpotifyTrackingInterruption) {
		t.Helper()
		row, err := db.Read().GetSpotifyTracking(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		gaps, err := db.Read().ListSpotifyTrackingInterruptions(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return row, gaps
	}
	reject := func() {
		t.Helper()
		before, err := store.LoadCredentials(ctx, account.SpotifyID)
		if err != nil {
			t.Fatal(err)
		}
		if saved, err := store.CompareAndSwapCredentials(ctx, account.SpotifyID, before, spotify.Credentials{ReauthRequired: true}); err != nil || !saved {
			t.Fatalf("record rejected credential: saved=%v, error %v", saved, err)
		}
	}
	lastCheck := time.Now().Add(-time.Minute)
	checkAt(lastCheck, lastCheck)
	reject()
	row, gaps := status()
	if row.InterruptionCount != 1 || row.RecordedSinceMS != lastCheck.UnixMilli() || len(gaps) != 1 ||
		gaps[0].Cause != "authorization" || gaps[0].EndedAtMS.Valid || gaps[0].StartedAtMS < lastCheck.UnixMilli() ||
		row.LastCheckedAtMS.Int64 != lastCheck.UnixMilli() {
		t.Fatalf("unexpected interruption: %+v, %+v", row, gaps)
	}
	opened := gaps[0]

	if _, err := repo.SaveSpotifyLogin(ctx, account); err != nil {
		t.Fatal(err)
	}
	start := time.UnixMilli(opened.StartedAtMS)
	checkAt(lastCheck, start.Add(time.Minute))
	if _, gaps := status(); len(gaps) != 1 || gaps[0] != opened {
		t.Fatalf("a check started before the interruption changed it: %+v", gaps)
	}
	resumed := start.Add(2 * time.Minute)
	checkAt(start.Add(time.Minute), resumed)
	row, gaps = status()
	if row.InterruptionCount != 1 || len(gaps) != 1 || gaps[0].StartedAtMS != opened.StartedAtMS ||
		gaps[0].EndedAtMS.Int64 != resumed.UnixMilli() || row.LastCheckedAtMS.Int64 != resumed.UnixMilli() {
		t.Fatalf("recovered account lost its interruption: %+v, %+v", row, gaps)
	}

	idle := resumed.Add(10 * time.Minute)
	checkAt(idle, idle)
	if row, gaps := status(); row.InterruptionCount != 1 || len(gaps) != 1 || row.LastCheckedAtMS.Int64 != idle.UnixMilli() {
		t.Fatalf("an ordinary check should keep the interruptions: %+v, %+v", row, gaps)
	}
	later := idle.Add(time.Hour)
	checkAt(later, later)
	row, gaps = status()
	if row.InterruptionCount != 2 || len(gaps) != 2 || gaps[0].Cause != "collection" ||
		gaps[0].StartedAtMS != idle.UnixMilli() || gaps[0].EndedAtMS.Int64 != later.UnixMilli() ||
		gaps[1].EndedAtMS.Int64 != resumed.UnixMilli() {
		t.Fatalf("an hour between checks should add an interruption and keep the earlier one: %+v, %+v", row, gaps)
	}

	// A second rejection keeps the open interruption.
	if _, err := repo.SaveSpotifyLogin(ctx, account); err != nil {
		t.Fatal(err)
	}
	reject()
	if _, err := repo.SaveSpotifyLogin(ctx, account); err != nil {
		t.Fatal(err)
	}
	reject()
	row, gaps = status()
	openGaps := 0
	for _, gap := range gaps {
		if !gap.EndedAtMS.Valid {
			openGaps++
		}
	}
	if row.InterruptionCount != 3 || len(gaps) != 3 || openGaps != 1 {
		t.Fatalf("a repeated rejection opened another interruption: %+v, %+v", row, gaps)
	}
}

func TestSpotifyRejectionAfterStalledCollectionStartsAtLastCheck(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo, store := repository{db: db}, spotifydb.New(db)
	account := oauthflow.Account{SpotifyID: "listener", DisplayName: "Listener", AccessToken: "a", RefreshToken: "r"}
	id, err := repo.SaveSpotifyLogin(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	lastCheck := time.Now().Add(-3 * time.Hour)
	if err := store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
		return tx.RecordTrackingCheck(ctx, account.SpotifyID, lastCheck, lastCheck)
	}); err != nil {
		t.Fatal(err)
	}
	before, err := store.LoadCredentials(ctx, account.SpotifyID)
	if err != nil {
		t.Fatal(err)
	}
	if saved, err := store.CompareAndSwapCredentials(ctx, account.SpotifyID, before, spotify.Credentials{ReauthRequired: true}); err != nil || !saved {
		t.Fatalf("record rejected credential: saved=%v, error %v", saved, err)
	}
	gaps, err := db.Read().ListSpotifyTrackingInterruptions(ctx, id)
	if err != nil || len(gaps) != 1 || gaps[0].StartedAtMS != lastCheck.UnixMilli() || gaps[0].EndedAtMS.Valid {
		t.Fatalf("interruption should start at the last completed check: %+v, error %v", gaps, err)
	}
}

func TestSpotifyTrackingHistoryIsBounded(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo, store := repository{db: db}, spotifydb.New(db)
	account := oauthflow.Account{SpotifyID: "listener", DisplayName: "Listener", AccessToken: "a", RefreshToken: "r"}
	id, err := repo.SaveSpotifyLogin(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	first := time.Now().Add(-1000 * time.Hour)
	at := first
	for range 61 {
		if err := store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
			return tx.RecordTrackingCheck(ctx, account.SpotifyID, at, at)
		}); err != nil {
			t.Fatal(err)
		}
		at = at.Add(2 * time.Hour)
	}
	row, err := db.Read().GetSpotifyTracking(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	gaps, err := db.Read().ListSpotifyTrackingInterruptions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	// Sixty two-hour gaps were recorded; the oldest ten were pruned and the
	// complete history starts where the newest pruned one ended.
	oldest := gaps[len(gaps)-1]
	if row.InterruptionCount != 60 || len(gaps) != 50 || row.RecordedSinceMS != oldest.StartedAtMS ||
		oldest.StartedAtMS != first.Add(20*time.Hour).UnixMilli() {
		t.Fatalf("history was not bounded: %+v, %d interruptions, oldest %+v", row, len(gaps), oldest)
	}
}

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
		user.ImageURL != account.ImageURL || user.SpotifyAuthorizedAt.IsZero() {
		t.Fatalf("initial user = %+v, error %v", user, err)
	}
	authorizedAt := now.AddDate(0, -6, 0)
	if err := db.Write(ctx, func(tx *storage.Tx) error {
		if _, err := tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
			UserID: id, TokenType: "Bearer",
			AuthorizedAtMS: sql.NullInt64{Int64: authorizedAt.UnixMilli(), Valid: true},
			RefreshToken:   sql.NullString{String: account.RefreshToken, Valid: true},
		}); err != nil {
			return err
		}
		return tx.SetSpotifyReauthRequired(ctx, storedb.SetSpotifyReauthRequiredParams{ID: id, SpotifyReauthRequired: true})
	}); err != nil {
		t.Fatal(err)
	}
	account.AccessToken, account.RefreshToken = "rotated-access", ""
	if current, err := repo.SaveSpotifyLogin(ctx, account); err != nil || current != id {
		t.Fatalf("repeat login: user %d, error %v", current, err)
	}
	grant, err := db.Read().GetSpotifyCredentials(ctx, id)
	if err != nil || grant.RefreshToken.String != "fixture-refresh" || grant.AccessToken.String != "rotated-access" || grant.Revision != 3 {
		t.Fatalf("grant revision was not correctly updated: revision %d, error %v", grant.Revision, err)
	}
	user, err = repo.SessionUser(ctx, id)
	if err != nil || user.SpotifyReauthRequired || !user.SpotifyAuthorizedAt.Equal(authorizedAt) ||
		user.SpotifyAuthorizedAt.UnixMilli() != grant.AuthorizedAtMS.Int64 {
		t.Fatalf("repeat login did not clear reauth and preserve the grant date: %+v, error %v", user, err)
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
	account.RefreshToken = "new-refresh"
	if _, err := repo.SaveSpotifyLogin(ctx, account); err != nil {
		t.Fatal(err)
	}
	if user, err = repo.SessionUser(ctx, id); err != nil || user.ImageURL != account.ImageURL ||
		!user.SpotifyAuthorizedAt.After(authorizedAt) {
		t.Fatalf("repeat login did not update the picture and grant date: %+v, error %v", user, err)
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
