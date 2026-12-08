package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Kirari04/your_spotify/internal/session"
)

type testRepository struct {
	query   HistoryQuery
	ownerID int64
	updated []int64
}

func (r *testRepository) SessionUser(_ context.Context, id int64) (User, error) {
	return User{ID: id, DisplayName: "Listener", Timezone: "Europe/Helsinki"}, nil
}

func (r *testRepository) History(_ context.Context, query HistoryQuery) (HistoryPage, error) {
	r.query = query
	timestamp := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
	if query.Before != nil {
		return HistoryPage{Listens: []Listen{{ID: 7, TrackName: "Second", PlayedAt: timestamp}}}, nil
	}
	if query.Limit == 1 {
		return HistoryPage{
			Listens: []Listen{{ID: 8, TrackName: "First", PlayedAt: timestamp}},
			Next:    &HistoryPosition{ListenID: 8, PlayedAt: timestamp},
		}, nil
	}
	return HistoryPage{Listens: []Listen{{ID: 8, TrackName: "First", PlayedAt: timestamp}, {ID: 7, TrackName: "Second", PlayedAt: timestamp}}}, nil
}

func (r *testRepository) SetListensRemoved(_ context.Context, userID int64, ids []int64, _ bool) error {
	r.ownerID, r.updated = userID, slices.Clone(ids)
	return nil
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

func TestServerRoutesAndHistory(t *testing.T) {
	publicURL, err := url.Parse("https://stats.example.test")
	if err != nil {
		t.Fatal(err)
	}
	repo := &testRepository{}
	sessions := session.NewManager(make(testSessions), true)
	cookie, err := sessions.Issue(t.Context(), 5, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	server, err := New(Config{
		PublicURL: publicURL, Repository: repo, Sessions: sessions,
		Assets: fstest.MapFS{
			"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><title>YourSpotify</title>")},
			"assets/app.js": &fstest.MapFile{Data: []byte("export {};")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	request := func(method, path, body, origin string, credentials bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Connect-Protocol-Version", "1")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if credentials {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		return response
	}

	for path, status := range map[string]int{
		"/history": http.StatusOK, "/assets/app.js": http.StatusOK, "/assets/missing.js": http.StatusNotFound,
		"/api/unknown": http.StatusNotFound, "/healthz": http.StatusOK, "/healthz/": http.StatusNotFound,
		"/artist/a.b": http.StatusOK, "/metrics": http.StatusNotFound,
	} {
		t.Run(path, func(t *testing.T) {
			if result := request(http.MethodGet, path, "", "", false); result.Code != status {
				t.Fatalf("got %d, want %d", result.Code, status)
			}
		})
	}

	const history = "/api/yourspotify.v1.HistoryService/ListHistory"
	if result := request(http.MethodPost, history, "{}", "", false); result.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated history: %d %s", result.Code, result.Body)
	}
	result := request(http.MethodPost, history, `{"pageSize":1}`, publicURL.String(), true)
	if result.Code != http.StatusOK {
		t.Fatalf("history: %d %s", result.Code, result.Body)
	}
	var page struct {
		Listens       []struct{ ID string }
		NextPageToken string
	}
	if err := json.Unmarshal(result.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Listens) != 1 || page.Listens[0].ID != "8" || page.NextPageToken == "" {
		t.Fatalf("unexpected page: %+v", page)
	}
	result = request(http.MethodPost, history, `{"pageSize":1,"pageToken":"`+page.NextPageToken+`"}`, publicURL.String(), true)
	if result.Code != http.StatusOK || repo.query.UserID != 5 || repo.query.Before == nil || repo.query.Before.ListenID != 8 {
		t.Fatalf("cursor or account wasn't passed correctly: %+v", repo.query)
	}
	if result := request(http.MethodPost, history, `{"pageToken":"bad"}`, publicURL.String(), true); result.Code != http.StatusBadRequest {
		t.Fatalf("invalid cursor: %d %s", result.Code, result.Body)
	}
	if strings.Contains(result.Body.String(), "nextPageToken") {
		t.Fatalf("last page has another cursor: %s", result.Body)
	}

	const removal = "/api/yourspotify.v1.HistoryService/RemoveListens"
	if result := request(http.MethodPost, removal, `{"listenIds":["8"]}`, "https://elsewhere.example.test", true); result.Code != http.StatusForbidden {
		t.Fatalf("cross-site removal: %d %s", result.Code, result.Body)
	}
	crossSite := httptest.NewRequest(http.MethodPost, removal, strings.NewReader(`{"listenIds":["8"]}`))
	crossSite.AddCookie(cookie)
	crossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	crossSite.Header.Set("Content-Type", "application/json")
	blocked := httptest.NewRecorder()
	server.ServeHTTP(blocked, crossSite)
	if blocked.Code != http.StatusForbidden {
		t.Fatalf("cross-site request without Origin: %d", blocked.Code)
	}
	result = request(http.MethodPost, removal, `{"listenIds":["8"]}`, publicURL.String()+":443", true)
	if result.Code != http.StatusOK || repo.ownerID != 5 || !slices.Equal(repo.updated, []int64{8}) {
		t.Fatalf("owned removal: %d %s, owner %d, IDs %v", result.Code, result.Body, repo.ownerID, repo.updated)
	}

	result = request(http.MethodPost, "/api/yourspotify.v1.SessionService/Logout", "{}", publicURL.String(), true)
	if result.Code != http.StatusOK || !strings.Contains(result.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("logout: %d %s, cookie %s", result.Code, result.Body, result.Header().Get("Set-Cookie"))
	}
	if result := request(http.MethodPost, history, "{}", publicURL.String(), true); result.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session still authorized: %d", result.Code)
	}
}

func TestHistoryCursorRoundTrip(t *testing.T) {
	position := HistoryPosition{PlayedAt: time.Unix(-15, 123456789).UTC(), ListenID: 11}
	actual, err := decodeHistoryPosition(encodeHistoryPosition(position))
	if err != nil || actual.ListenID != position.ListenID || !actual.PlayedAt.Equal(position.PlayedAt) {
		t.Fatalf("round trip got %+v, %v; want %+v", actual, err, position)
	}
}
