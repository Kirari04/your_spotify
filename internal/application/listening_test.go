package application

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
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
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestSpotifyLoginPollAndImportFeedStatistics(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	db, err := storage.Open(ctx, filepath.Join(dataDir, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	played := time.Now().Add(-time.Minute).UTC().Truncate(time.Millisecond)
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/api/token":
			body = `{"access_token":"fixture-access","refresh_token":"fixture-refresh","token_type":"Bearer","expires_in":3600}`
		case "/v1/me":
			body = `{"id":"listener","display_name":"Listener"}`
		case "/v1/me/player/recently-played":
			body = fmt.Sprintf(`{"items":[{"played_at":%q,"track":{"id":"song","name":"Synthetic track","duration_ms":185000,"external_ids":{"isrc":"GB-ABC-19-12345"},"artists":[{"id":"artist","name":"Synthetic artist"}],"album":{"id":"album","name":"Synthetic album"}}}]}`, played.Format(time.RFC3339Nano))
		case "/v1/artists/artist":
			body = `{"id":"artist","name":"Synthetic artist","genres":["rock"]}`
		case "/v1/search":
			body = `{"tracks":{"items":[{"id":"song","name":"Synthetic track","duration_ms":185000,"external_ids":{"isrc":"GB-ABC-19-12345"},"artists":[{"id":"artist","name":"Synthetic artist"}],"album":{"id":"album","name":"Synthetic album"}}]}}`
		default:
			return nil, fmt.Errorf("unexpected Spotify path %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	persistence := spotifydb.New(db)
	queue, err := spotify.NewQueue(ctx, persistence, transport, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := spotify.NewClient(queue, persistence, spotify.OAuthConfig{
		ClientID: "fixture-public", ClientSecret: "fixture-secret", RedirectURL: "http://example.test/oauth/spotify/callback",
	})
	repo := repository{db: db, timezone: "UTC"}
	sessions := session.NewManager(repo, false)
	flow := oauthflow.New(loginProvider{client}, repo, sessions, false, nil)
	publicURL, err := url.Parse("http://example.test")
	if err != nil {
		t.Fatal(err)
	}
	serverConfig := httpserver.Config{
		PublicURL: publicURL, Repository: repo, Sessions: sessions,
		OAuthStart: http.HandlerFunc(flow.Start), OAuthReturn: http.HandlerFunc(flow.Callback),
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<title>YourSpotify</title>")}},
		Logger: slog.Default(),
	}
	imports, processedRows, err := newImports(db, client, dataDir, serverConfig.Logger)
	if err != nil {
		t.Fatal(err)
	}
	configureRPC(&serverConfig, db, localauth.New(db), time.UTC, client, imports, nil, nil)
	handler, err := httpserver.New(serverConfig)
	if err != nil {
		t.Fatal(err)
	}
	rpc := func(service string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		return callJSON(handler, "/api/yourspotify.v1."+service, cookie)
	}
	if response := rpc("StatisticsService/GetOverview", nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous statistics returned %d: %s", response.Code, response.Body)
	}
	start := httptest.NewRecorder()
	handler.ServeHTTP(start, httptest.NewRequest(http.MethodGet, "/oauth/spotify", nil))
	redirect, err := url.Parse(start.Header().Get("Location"))
	if err != nil || start.Code != http.StatusFound || redirect.Query().Get("state") == "" {
		t.Fatalf("Spotify authorization start returned %d, error %v", start.Code, err)
	}
	startCookies := start.Result().Cookies()
	if len(startCookies) != 1 {
		t.Fatalf("Spotify authorize returned %d cookies", len(startCookies))
	}
	request := httptest.NewRequest(http.MethodGet, "/oauth/spotify/callback?code=fixture&state="+url.QueryEscape(redirect.Query().Get("state")), nil)
	request.AddCookie(startCookies[0])
	callback := httptest.NewRecorder()
	handler.ServeHTTP(callback, request)
	callbackCookies := callback.Result().Cookies()
	if callback.Code != http.StatusSeeOther || callback.Header().Get("Location") != "/" || len(callbackCookies) != 2 {
		t.Fatalf("Spotify callback returned %d and %d cookies", callback.Code, len(callbackCookies))
	}

	pollContext, cancel := context.WithCancel(ctx)
	pollerDone := make(chan struct{})
	go func() {
		defer close(pollerDone)
		_ = spotify.NewPoller(client, persistence, false, nil).Run(pollContext)
	}()
	defer func() {
		cancel()
		<-pollerDone
		wait, release := context.WithTimeout(context.Background(), time.Second)
		defer release()
		if err := client.Drain(wait); err != nil {
			t.Errorf("drain test client: %v", err)
		}
	}()

	wait, release := context.WithTimeout(ctx, 3*time.Second)
	defer release()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		response := rpc("HistoryService/ListHistory", callbackCookies[1])
		if response.Code != http.StatusOK {
			t.Fatalf("history RPC returned %d: %s", response.Code, response.Body)
		}
		if strings.Contains(response.Body.String(), "Synthetic track") {
			if !strings.Contains(response.Body.String(), "Synthetic artist") {
				t.Fatalf("play omitted its artist credit: %s", response.Body)
			}
			break
		}
		select {
		case <-wait.Done():
			t.Fatal("Spotify poller did not store the play before the test deadline")
		case <-ticker.C:
		}
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("imports", "StreamingHistory.json")
	if err != nil {
		t.Fatal(err)
	}
	history := `[{"endTime":"2024-01-02 12:45","artistName":"Synthetic artist","trackName":"Synthetic track","msPlayed":40000}]`
	_, _ = io.WriteString(part, history)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	startUploadQuery := fmt.Sprintf("format=privacy&files=2&bytes=%d", 2*len(history))
	upload := func(query, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/history-import/upload?"+query, bytes.NewReader(body.Bytes()))
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Origin", origin)
		req.Header.Set("Idempotency-Key", "1234567890abcdef1234567890abcdef")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	if response := upload(startUploadQuery, publicURL.String(), nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous upload returned %d", response.Code)
	}
	if response := upload(startUploadQuery, "https://external.test", callbackCookies[1]); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin upload returned %d", response.Code)
	}
	response := upload(startUploadQuery, publicURL.String(), callbackCookies[1])
	var uploaded struct {
		ID, Status string
		Files      int
	}
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &uploaded) != nil ||
		uploaded.ID == "" || uploaded.Status != "uploading" || uploaded.Files != 1 {
		t.Fatalf("first upload batch returned %d: %s", response.Code, response.Body)
	}
	response = upload("import="+uploaded.ID+"&offset=1", publicURL.String(), callbackCookies[1])
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &uploaded) != nil ||
		uploaded.Status != "queued" || uploaded.Files != 2 {
		t.Fatalf("final upload batch returned %d: %s", response.Code, response.Body)
	}

	workerContext, stopWorker := context.WithCancel(ctx)
	importDone := make(chan error, 1)
	go func() { importDone <- imports.Run(workerContext) }()
	defer func() {
		stopWorker()
		if err := <-importDone; err != nil && workerContext.Err() == nil {
			t.Errorf("run import worker: %v", err)
		}
	}()
	for {
		jobs := rpc("ImportService/ListImports", callbackCookies[1])
		if jobs.Code != http.StatusOK {
			t.Fatalf("list imports returned %d: %s", jobs.Code, jobs.Body)
		}
		if strings.Contains(jobs.Body.String(), "success") {
			break
		}
		select {
		case <-wait.Done():
			t.Fatalf("history import did not complete: %s", jobs.Body)
		case <-ticker.C:
		}
	}
	response = rpc("StatisticsService/GetOverview", callbackCookies[1])
	var overview struct {
		Total    struct{ Listens string }
		Timezone string
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &overview) != nil ||
		overview.Total.Listens != "2" || overview.Timezone != "UTC" {
		t.Fatalf("overview returned %d: %s", response.Code, response.Body)
	}
	if count := processedRows(); count != 2 {
		t.Fatalf("committed import rows = %d, want 2", count)
	}
}

func callJSON(handler http.Handler, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Connect-Protocol-Version", "1")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
