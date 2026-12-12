package importservice

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
)

func TestMatchSearch(t *testing.T) {
	key := historyimport.Lookup{Title: "Début (Live)", Artist: "Björk"}
	candidate := func(id, isrc, name string, artists ...string) trackResponse {
		var item trackResponse
		item.ID, item.ExternalIDs.ISRC, item.Name = id, isrc, name
		for _, artist := range artists {
			item.Artists = append(item.Artists, spotify.ArtistCredit{Name: artist, ID: "artist"})
		}
		return item
	}
	exact := candidate("live", "US-123", "DÉBUT  (live)", "BJÖRK")
	featured := candidate("guest", "", "Début (Live)", "Other", "Björk")
	studio := candidate("studio", "", "Début", "Björk")
	other := candidate("other", "", "Début (Live)", "Other")
	for _, tc := range []struct {
		name  string
		items []trackResponse
		want  string
	}{
		{"later result", []trackResponse{studio, other, exact}, "live"},
		{"wrong recording", []trackResponse{studio, other}, ""},
		{"featured artist", []trackResponse{featured}, "guest"},
		{"primary credit wins", []trackResponse{featured, exact}, "live"},
		{"same recording", []trackResponse{exact, candidate("album", "us123", key.Title, key.Artist)}, "live"},
		{"different recordings", []trackResponse{exact, candidate("album", "US456", key.Title, key.Artist)}, ""},
		{"unverified releases", []trackResponse{exact, candidate("album", "", key.Title, key.Artist)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := matchSearch(key, tc.items)
			if ok != (tc.want != "") || (ok && got.ID != tc.want) {
				t.Fatalf("matched %q, ok=%t, want %q", got.ID, ok, tc.want)
			}
		})
	}
}

func TestBasicImportKeepsVersionAcrossFallback(t *testing.T) {
	var searches int
	s, _, alice, _ := fixture(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/v1/search" {
			return response(http.StatusNotFound, "{}"), nil
		}
		searches++
		if strings.Contains(req.URL.Query().Get("q"), "(Live)") {
			return response(http.StatusOK, `{"tracks":{"items":[]}}`), nil
		}
		return response(http.StatusOK, `{"tracks":{"items":[`+track+`]}}`), nil
	})
	live := strings.Replace(strings.Replace(privacyPlay, "A & B", "A & B (Live)", 1), "12:45", "12:40", 1)
	job := upload(t, s, alice.ID, historyimport.Privacy, live, live, privacyPlay)
	runOne(t, s)
	status(t, s, alice.ID, job.ID, StatusDone)
	page, err := s.db.ListHistory(t.Context(), storage.HistoryQuery{UserID: alice.ID})
	must(t, err)
	if len(page.Listens) != 1 || searches != 3 {
		t.Fatalf("got %d plays and %d searches, want one studio play and three searches", len(page.Listens), searches)
	}
}

func TestAmbiguousBasicSearchDoesNotBroadenOrRepeat(t *testing.T) {
	var searches int
	live := strings.ReplaceAll(track, "A & B", "A & B (Live)")
	other := strings.NewReplacer("returned", "other", "ab-cde-24-00001", "ab-cde-24-00002").Replace(live)
	s, _, alice, _ := fixture(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/v1/search" {
			return response(http.StatusNotFound, "{}"), nil
		}
		searches++
		return response(http.StatusOK, `{"tracks":{"items":[`+live+","+other+`]}}`), nil
	})
	row := strings.Replace(privacyPlay, "A & B", "A & B (Live)", 1)
	job := upload(t, s, alice.ID, historyimport.Privacy, row, row)
	runOne(t, s)
	status(t, s, alice.ID, job.ID, StatusDone)
	page, err := s.db.ListHistory(t.Context(), storage.HistoryQuery{UserID: alice.ID})
	must(t, err)
	if len(page.Listens) != 0 || searches != 1 {
		t.Fatalf("got %d plays and %d searches, want zero plays and one search", len(page.Listens), searches)
	}
}
