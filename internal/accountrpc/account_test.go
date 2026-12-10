package accountrpc_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/Kirari04/your_spotify/internal/accountrpc"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/localauth"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	adminCookie = "synthetic-admin-session"
	userCookie  = "synthetic-user-session"
	shareToken  = "synthetic-migrated-share-token"
	access      = "synthetic-access-secret"
	refresh     = "synthetic-refresh-secret"
)

type cookieKey struct{}

type fixture struct {
	db      *storage.Store
	handler http.Handler
	admin   int64
	user    int64
}

func setup(t *testing.T) fixture {
	t.Helper()
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "accounts.sqlite"))
	must(t, err)
	t.Cleanup(func() { must(t, db.Close()) })
	admin := createUser(t, db, "Admin", adminCookie, true)
	user := createUser(t, db, "Listener", userCookie, false)

	publicURL, err := url.Parse("https://stats.example.test")
	must(t, err)
	svc := accountrpc.New(db, func(ctx context.Context) (int64, error) {
		token, _ := ctx.Value(cookieKey{}).(string)
		hash := sha256.Sum256([]byte(token))
		record, err := db.Read().GetSessionUser(ctx, storedb.GetSessionUserParams{
			TokenHash: hash[:], NowMS: time.Now().UnixMilli(),
		})
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return record.ID, err
	}, func(ctx context.Context) ([32]byte, bool) {
		token, ok := ctx.Value(cookieKey{}).(string)
		return sha256.Sum256([]byte(token)), ok
	}, localauth.New(db), publicURL)
	server := connect.NewServer()
	yourspotifyv1connect.RegisterAccountServiceHandler(server, svc)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie("test_session"); err == nil {
			r = r.WithContext(context.WithValue(r.Context(), cookieKey{}, cookie.Value))
		}
		mux.ServeHTTP(w, r)
	})
	return fixture{db: db, handler: handler, admin: admin, user: user}
}

func createUser(t *testing.T, db *storage.Store, name, cookie string, admin bool) int64 {
	t.Helper()
	ctx := t.Context()
	var id int64
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		user, err := tx.CreateUser(ctx, storedb.CreateUserParams{
			SpotifyID: "spotify-" + name, DisplayName: name, Admin: admin, SpotifyReauthRequired: !admin,
		})
		if err != nil {
			return err
		}
		id = user.ID
		hash := sha256.Sum256([]byte(cookie))
		return tx.CreateSession(ctx, storedb.CreateSessionParams{
			TokenHash: hash[:], UserID: id, ExpiresAtMS: time.Now().Add(time.Hour).UnixMilli(),
		})
	}))
	return id
}

func request(ctx context.Context, f fixture, cookie, method, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/yourspotify.v1.AccountService/"+method, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Connect-Protocol-Version", "1")
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: "test_session", Value: cookie})
	}
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	return w
}

func rpc(t *testing.T, f fixture, cookie, method, body string, status int, out proto.Message) {
	t.Helper()
	w := request(t.Context(), f, cookie, method, body)
	if w.Code != status {
		t.Fatalf("%s returned %d, want %d: %s", method, w.Code, status, w.Body)
	}
	for _, secret := range []string{access, refresh, "spotify-Listener", "spotify-Admin"} {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatalf("%s disclosed private data", method)
		}
	}
	if out != nil {
		must(t, protojson.Unmarshal(w.Body.Bytes(), out))
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertProto(t *testing.T, got, want proto.Message) {
	t.Helper()
	if !proto.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOwnerPreferences(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	wantDefaults := &v1.Preferences{
		Theme: "follow", DateFormat: "default", WeekStartsOn: 1, Metric: "number",
		StatsPeriod: "30d", TopItems: 10, GroupHistory: true,
	}
	prefs := new(v1.GetPreferencesResponse)
	rpc(t, f, userCookie, "GetPreferences", "{}", 200, prefs)
	assertProto(t, prefs, &v1.GetPreferencesResponse{DisplayName: "Listener", Preferences: wantDefaults})

	saved := new(v1.UpdatePreferencesResponse)
	rpc(t, f, userCookie, "UpdatePreferences", `{"theme":"dark","timezone":"Europe/Helsinki","dateFormat":"es-419","weekStartsOn":0,"metric":"duration","statsPeriod":"12m","topItems":50,"groupHistory":false}`, 200, saved)
	want := &v1.Preferences{
		Theme: "dark", Timezone: "Europe/Helsinki", DateFormat: "es-419", Metric: "duration",
		StatsPeriod: "12m", TopItems: 50,
	}
	assertProto(t, saved.GetPreferences(), want)

	for _, invalid := range []string{
		`"theme":"auto"`, `"timezone":"Local"`, `"timezone":"invalid/zone"`, `"weekStartsOn":7`,
		`"dateFormat":"en_US"`, `"metric":"count"`, `"statsPeriod":"hour"`, `"statsPeriod":"90d"`, `"topItems":0`, `"topItems":51`,
	} {
		rpc(t, f, userCookie, "UpdatePreferences", "{"+invalid+`,"groupHistory":true}`, 400, nil)
	}
	rpc(t, f, userCookie, "UpdatePreferences", "{}", 200, saved)
	assertProto(t, saved.GetPreferences(), want)

	rpc(t, f, userCookie, "UpdatePreferences", `{"timezone":""}`, 200, saved)
	want.Timezone = ""
	assertProto(t, saved.GetPreferences(), want)
	row, err := f.db.Read().GetUserSettings(ctx, f.user)
	must(t, err)
	if row.Timezone.Valid {
		t.Fatal("clearing timezone must store NULL")
	}
	rpc(t, f, adminCookie, "GetPreferences", "{}", 200, prefs)
	assertProto(t, prefs, &v1.GetPreferencesResponse{DisplayName: "Admin", Preferences: wantDefaults})

	statuses := make(chan int, 2)
	for _, body := range []string{`{"theme":"light"}`, `{"statsPeriod":"7d"}`} {
		go func() { statuses <- request(ctx, f, userCookie, "UpdatePreferences", body).Code }()
	}
	for range 2 {
		if code := <-statuses; code != 200 {
			t.Fatalf("concurrent update returned %d", code)
		}
	}
	rpc(t, f, userCookie, "GetPreferences", "{}", 200, prefs)
	want.Theme, want.StatsPeriod = "light", "7d"
	assertProto(t, prefs.GetPreferences(), want)
}

func TestLegacyStatsPeriods(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	for legacy, want := range map[string]string{"day": "30d", "week": "7d", "month": "30d", "year": "12m"} {
		// Settings saved by earlier versions, or imported from MongoDB.
		must(t, f.db.Write(ctx, func(tx *storage.Tx) error {
			current, err := tx.GetUserSettings(ctx, f.user)
			if err != nil {
				return err
			}
			return tx.PutUserSettings(ctx, storedb.PutUserSettingsParams{
				UserID: f.user, HistoryLine: current.HistoryLine, PreferredStatsPeriod: legacy,
				NbElements: current.NbElements, MetricUsed: current.MetricUsed, DarkMode: current.DarkMode,
				Timezone: current.Timezone, DateFormat: current.DateFormat, WeekStartsOn: current.WeekStartsOn,
			})
		}))
		prefs := new(v1.GetPreferencesResponse)
		rpc(t, f, userCookie, "GetPreferences", "{}", 200, prefs)
		if got := prefs.GetPreferences().GetStatsPeriod(); got != want {
			t.Fatalf("stored %q read as %q, want %q", legacy, got, want)
		}
		// Older clients may still send a calendar unit.
		saved := new(v1.UpdatePreferencesResponse)
		rpc(t, f, userCookie, "UpdatePreferences", `{"statsPeriod":"`+legacy+`"}`, 200, saved)
		if got := saved.GetPreferences().GetStatsPeriod(); got != want {
			t.Fatalf("saving %q returned %q, want %q", legacy, got, want)
		}
	}
}

func TestRenameAndShareScopes(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	must(t, f.db.Write(ctx, func(tx *storage.Tx) error {
		return tx.SetUserShareToken(ctx, storedb.SetUserShareTokenParams{ID: f.user, ShareToken: text(shareToken)})
	}))
	prefs := new(v1.GetPreferencesResponse)
	rpc(t, f, userCookie, "GetPreferences", "{}", 200, prefs)
	if prefs.GetShareToken() != shareToken {
		t.Fatalf("migrated token was not preserved: %q", prefs.GetShareToken())
	}
	for _, cookie := range []string{"", shareToken} {
		rpc(t, f, cookie, "GetPreferences", "{}", 401, nil)
		rpc(t, f, cookie, "UpdatePreferences", `{"theme":"dark"}`, 401, nil)
		rpc(t, f, cookie, "ChangeDisplayName", `{"displayName":"Guest Edit"}`, 401, nil)
		rpc(t, f, cookie, "ManageShareLink", `{"action":"ACTION_REVOKE"}`, 401, nil)
	}
	for _, name := range []string{"x", "  ", strings.Repeat("😀", 33)} {
		body, err := json.Marshal(map[string]string{"displayName": name})
		must(t, err)
		rpc(t, f, userCookie, "ChangeDisplayName", string(body), 400, nil)
	}
	rpc(t, f, userCookie, "ChangeDisplayName", `{"displayName":"  Renée  "}`, 200, nil)
	rpc(t, f, userCookie, "ManageShareLink", `{"action":99}`, 400, nil)
	share := new(v1.ManageShareLinkResponse)
	old := shareToken
	for range 2 {
		rpc(t, f, userCookie, "ManageShareLink", `{"action":"ACTION_ROTATE"}`, 200, share)
		if share.GetShareToken() == "" || share.GetShareToken() == old {
			t.Fatalf("rotation returned %q", share.GetShareToken())
		}
		_, err := f.db.Read().GetUserByShareToken(ctx, text(old))
		assertMissing(t, err)
		owner, err := f.db.Read().GetUserByShareToken(ctx, text(share.GetShareToken()))
		must(t, err)
		if owner.ID != f.user || owner.DisplayName != "  Renée  " {
			t.Fatalf("share resolved to user %d with display name %q", owner.ID, owner.DisplayName)
		}
		old = share.GetShareToken()
	}
	for range 2 {
		rpc(t, f, userCookie, "ManageShareLink", `{"action":"ACTION_REVOKE"}`, 200, share)
		assertProto(t, share, &v1.ManageShareLinkResponse{})
	}
	_, err := f.db.Read().GetUserByShareToken(ctx, text(old))
	assertMissing(t, err)
	row, err := f.db.Read().GetUser(ctx, f.user)
	must(t, err)
	if row.ShareToken.Valid {
		t.Fatal("revocation must store NULL")
	}
	rpc(t, f, adminCookie, "GetPreferences", "{}", 200, prefs)
	if prefs.GetDisplayName() != "Admin" || prefs.GetShareToken() != "" {
		t.Fatal("owner changes affected another account")
	}
}

func TestAdminScopesSettingsAndDeletion(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	userID := strconv.FormatInt(f.user, 10)
	body := fmt.Sprintf(`{"id":%q}`, userID)
	listen, job := seedOwnedData(t, f)
	rpc(t, f, userCookie, "GetPreferences", "{}", 200, nil)
	for method, body := range map[string]string{
		"GetAdminSettings": "{}", "UpdateAdminSettings": `{"spotifyDailyBudget":500}`, "ListUsers": "{}",
		"DeleteUser": body, "SetUserAdmin": fmt.Sprintf(`{"id":%q,"admin":true}`, userID),
	} {
		rpc(t, f, "", method, body, 401, nil)
		rpc(t, f, userCookie, method, body, 403, nil)
	}
	settings := new(v1.GetAdminSettingsResponse)
	rpc(t, f, adminCookie, "GetAdminSettings", "{}", 200, settings)
	defaults := &v1.AdminSettings{AllowRegistrations: true, AllowAffinity: true, SpotifyDailyBudget: 4500, SpotifyHourlyBudget: 300}
	assertProto(t, settings.GetSettings(), defaults)
	rpc(t, f, adminCookie, "UpdateAdminSettings", `{"allowRegistrations":false,"spotifyDailyBudget":499}`, 400, nil)
	rpc(t, f, adminCookie, "UpdateAdminSettings", `{"allowRegistrations":false,"spotifyHourlyBudget":49}`, 400, nil)
	rpc(t, f, adminCookie, "GetAdminSettings", "{}", 200, settings)
	assertProto(t, settings.GetSettings(), defaults)
	rpc(t, f, adminCookie, "UpdateAdminSettings", `{"spotifyHourlyBudget":50}`, 200, settings)
	assertProto(t, settings.GetSettings(), &v1.AdminSettings{AllowRegistrations: true, AllowAffinity: true, SpotifyDailyBudget: 4500, SpotifyHourlyBudget: 50})

	statuses := make(chan int, 2)
	for _, patch := range []string{`{"allowRegistrations":false}`, `{"allowAffinity":false,"spotifyDailyBudget":500}`} {
		go func() { statuses <- request(ctx, f, adminCookie, "UpdateAdminSettings", patch).Code }()
	}
	for range 2 {
		if code := <-statuses; code != 200 {
			t.Fatalf("concurrent admin update returned %d", code)
		}
	}
	rpc(t, f, adminCookie, "GetAdminSettings", "{}", 200, settings)
	// Updates that omit the hourly limit keep it.
	assertProto(t, settings.GetSettings(), &v1.AdminSettings{SpotifyDailyBudget: 500, SpotifyHourlyBudget: 50})

	users := new(v1.ListUsersResponse)
	rpc(t, f, adminCookie, "ListUsers", "{}", 200, users)
	assertProto(t, users, &v1.ListUsersResponse{Users: []*v1.ListedUser{
		{Id: strconv.FormatInt(f.admin, 10), DisplayName: "Admin", Admin: true},
		{Id: userID, DisplayName: "Listener", SpotifyReauthRequired: true},
	}})
	rpc(t, f, adminCookie, "DeleteUser", `{"id":"spotify-Listener"}`, 400, nil)
	rpc(t, f, adminCookie, "SetUserAdmin", `{"id":"9223372036854775807","admin":true}`, 404, nil)
	rpc(t, f, adminCookie, "DeleteUser", body, 200, nil)
	rpc(t, f, adminCookie, "DeleteUser", body, 404, nil)

	_, err := f.db.Read().GetUserSettings(ctx, f.user)
	assertMissing(t, err)
	_, err = f.db.Read().GetSpotifyCredentials(ctx, f.user)
	assertMissing(t, err)
	_, err = f.db.Read().GetImportJob(ctx, job)
	assertMissing(t, err)
	_, err = f.db.Read().GetListen(ctx, storedb.GetListenParams{ID: listen, UserID: f.user})
	assertMissing(t, err)
	credits, err := f.db.Read().ListListenArtists(ctx, []int64{listen})
	must(t, err)
	blacklist, err := f.db.Read().ListBlacklistedArtistIDs(ctx, f.user)
	must(t, err)
	if len(credits) != 0 || len(blacklist) != 0 {
		t.Fatalf("deleted account retained %d listen credits and %d blacklist entries", len(credits), len(blacklist))
	}
	_, err = f.db.Read().GetUserByShareToken(ctx, text(shareToken))
	assertMissing(t, err)
	_, err = f.db.Read().GetTrackBySpotifyID(ctx, "shared-track")
	must(t, err)
	adminHistory, err := f.db.ListHistory(ctx, storage.HistoryQuery{UserID: f.admin, PageSize: 1})
	must(t, err)
	if len(adminHistory.Listens) != 1 {
		t.Fatalf("another account's history was affected: %v", adminHistory)
	}
	replacement := createUser(t, f.db, "New listener", "synthetic-new-session", false)
	if replacement <= f.user {
		t.Fatalf("replacement ID %d must be greater than deleted ID %d", replacement, f.user)
	}
	rpc(t, f, userCookie, "GetPreferences", "{}", 401, nil)
	rpc(t, f, userCookie, "ChangeDisplayName", `{"displayName":"Stale Edit"}`, 401, nil)
	rpc(t, f, adminCookie, "ListUsers", "{}", 200, users)
	if len(users.GetUsers()) != 2 || users.GetUsers()[1].GetDisplayName() != "New listener" {
		t.Fatalf("unexpected users after replacement: %v", users)
	}
}

func TestLastAdminGuardSerializesRoleChangeAndDeletion(t *testing.T) {
	f := setup(t)
	admin := fmt.Sprintf(`{"id":"%d"}`, f.admin)
	user := fmt.Sprintf(`{"id":"%d","admin":true}`, f.user)
	for _, method := range []string{"SetUserAdmin", "DeleteUser"} {
		w := request(t.Context(), f, adminCookie, method, admin)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"code":"failed_precondition"`) {
			t.Fatalf("%s for the last admin returned %d: %s", method, w.Code, w.Body)
		}
	}
	rpc(t, f, adminCookie, "SetUserAdmin", user, 200, nil)
	rpc(t, f, userCookie, "ListUsers", "{}", 200, nil)

	// Each admin relinquishes their own role. One must fail even though both
	// initially have permission, and the winner may have deleted their session.
	statuses := make(chan int, 2)
	go func() { statuses <- request(t.Context(), f, adminCookie, "DeleteUser", admin).Code }()
	go func() {
		statuses <- request(t.Context(), f, userCookie, "SetUserAdmin", fmt.Sprintf(`{"id":"%d","admin":false}`, f.user)).Code
	}()
	a, b := <-statuses, <-statuses
	if min(a, b) != 200 || max(a, b) != 400 {
		t.Fatalf("concurrent admin changes returned %d and %d, want 200 and 400", a, b)
	}
	count, err := f.db.Read().CountAdmins(t.Context())
	must(t, err)
	if count != 1 {
		t.Fatalf("got %d admins, want 1", count)
	}
}

func seedOwnedData(t *testing.T, f fixture) (listen, job int64) {
	t.Helper()
	ctx := t.Context()
	must(t, f.db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
			UserID: f.user, AccessToken: text(access), RefreshToken: text(refresh), TokenType: "Bearer",
		})
		if err != nil {
			return err
		}
		if err := tx.SetUserShareToken(ctx, storedb.SetUserShareTokenParams{ID: f.user, ShareToken: text(shareToken)}); err != nil {
			return err
		}
		artist, err := tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: "shared-artist"})
		if err != nil {
			return err
		}
		track, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "shared-track"})
		if err != nil {
			return err
		}
		input := storage.ListenInput{
			UserID: f.user, OriginalTrackID: track.ID, PrimaryArtistID: sql.NullInt64{Int64: artist.ID, Valid: true},
			ArtistIDs: []int64{artist.ID}, PlayedAt: time.Now(),
		}
		listen, err = tx.InsertListen(ctx, input)
		if err != nil {
			return err
		}
		input.UserID = f.admin
		if _, err := tx.InsertListen(ctx, input); err != nil {
			return err
		}
		if err := tx.SetArtistBlacklisted(ctx, f.user, artist.ID, true); err != nil {
			return err
		}
		stored, err := tx.CreateImportJob(ctx, storedb.CreateImportJobParams{
			UserID: f.user, Kind: "history", Status: "pending", MetadataJSON: "{}",
		})
		job = stored.ID
		return err
	}))
	return listen, job
}

func assertMissing(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("got %v, want %v", err, sql.ErrNoRows)
	}
}

func text(value string) sql.NullString {
	return sql.NullString{String: value, Valid: true}
}
