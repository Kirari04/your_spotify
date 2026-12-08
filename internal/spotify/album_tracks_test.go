package spotify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestAlbumTracksKeepsReleaseOrderAndRejectsPartialResults(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &requestMemory{}
				q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
					if req.URL.Host != "api.spotify.com" || req.URL.Path != "/v1/albums/release/tracks" ||
						req.URL.Query().Get("limit") != "50" {
						return nil, errors.New("unexpected album page request")
					}
					switch req.URL.Query().Get("offset") {
					case "0":
						items := make([]map[string]any, albumPageSize)
						for i := range items {
							items[i] = map[string]any{"id": fmt.Sprint(i), "disc_number": 1, "track_number": i + 1}
						}
						page, err := json.Marshal(map[string]any{"items": items, "next": "https://wrong.example/page"})
						return jsonResponse(http.StatusOK, string(page)), err
					case "50":
						if fail {
							return jsonResponse(http.StatusServiceUnavailable, "{}"), nil
						}
						return jsonResponse(http.StatusOK, `{"items":[{"id":"disc-two","disc_number":2,"track_number":1}],"next":null}`), nil
					default:
						return nil, errors.New("unexpected album offset")
					}
				}, DefaultMinDelay)
				client := testClient(q, &credentialMemory{credentials: Credentials{
					AccessToken: "fixture", ExpiresAt: time.Now().Add(time.Hour),
				}})
				tracks, err := client.AlbumTracks(t.Context(), "owner", "release")
				if fail {
					if err == nil || tracks != nil {
						t.Fatalf("failed page exposed a partial tracklist: %v, %v", tracks, err)
					}
				} else if err != nil || len(tracks) != albumPageSize+1 || tracks[0].ID != "0" || tracks[50].ID != "disc-two" || tracks[50].DiscNumber != 2 {
					t.Fatalf("unexpected tracklist: %v, %v", tracks, err)
				}
				if len(store.events) != 2 || store.events[0].Source != SourceAlbums || store.events[1].Source != SourceAlbums {
					t.Fatalf("album quota accounting = %+v", store.events)
				}
			})
		})
	}
}
