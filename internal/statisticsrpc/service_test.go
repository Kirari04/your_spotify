package statisticsrpc

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/httpserver"
	"github.com/Kirari04/your_spotify/internal/session"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	statsPath = "/yourspotify.v1.StatisticsService/"
	shareKey  = "owner-share-secret"
)

type fixture struct {
	db          *storage.Store
	handler     http.Handler
	owner, peer int64
	cookie      *http.Cookie
}

func testFixture(t *testing.T, options ...Option) fixture {
	t.Helper()
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "rpc.sqlite"))
	check(t, err)
	t.Cleanup(func() { _ = db.Close() })
	f := fixture{db: db}
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		owner, err := tx.CreateUser(ctx, storedb.CreateUserParams{
			SpotifyID: "spotify-owner", DisplayName: "Owner", ShareToken: sql.NullString{String: shareKey, Valid: true},
		})
		check(t, err)
		peer, err := tx.CreateUser(ctx, storedb.CreateUserParams{
			SpotifyID: "spotify-peer", DisplayName: "Peer", ShareToken: sql.NullString{String: "peer-share-secret", Valid: true},
		})
		check(t, err)
		f.owner, f.peer = owner.ID, peer.ID
		check(t, tx.SetSpotifyProfile(ctx, storedb.SetSpotifyProfileParams{
			ImageURL: "https://i.scdn.co/image/peer", SpotifyID: "spotify-peer",
		}))
		check(t, tx.PutUserSettings(ctx, storedb.PutUserSettingsParams{
			UserID: f.owner, HistoryLine: true, PreferredStatsPeriod: "day", NbElements: 1,
			MetricUsed: "duration", DarkMode: "follow", DateFormat: "default",
			Timezone: sql.NullString{String: "America/New_York", Valid: true}, WeekStartsOn: 1,
		}))
		artist, err := tx.UpsertArtist(ctx, storedb.UpsertArtistParams{
			SpotifyID: "artist", Name: "Artist", MetadataJSON: `{"images":[{"url":"https://img.example/artist"}]}`,
		})
		check(t, err)
		album, err := tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{
			SpotifyID: "album", Name: "Album", CoverURL: "https://img.example/album",
		})
		check(t, err)
		albumID := sql.NullInt64{Int64: album.ID, Valid: true}
		addTrack := func(id, name string) int64 {
			track, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: id, Name: name, AlbumID: albumID})
			check(t, err)
			check(t, tx.ReplaceTrackArtists(ctx, track.ID, []int64{artist.ID}))
			return track.ID
		}
		shared := addTrack("shared", "Shared")
		ownerOnly := addTrack("owner-only", "Owner Only")
		peerOnly := addTrack("peer-only", "Peer Only")
		midnight := time.Date(2024, 1, 2, 5, 0, 0, 0, time.UTC)
		addPlay := func(userID, trackID int64, after time.Duration, duration uint32, removed, blacklisted bool) {
			_, err := tx.InsertListen(ctx, storage.ListenInput{
				UserID: userID, OriginalTrackID: trackID, PlayedAt: midnight.Add(after), DurationMS: duration,
				AlbumID: albumID, PrimaryArtistID: sql.NullInt64{Int64: artist.ID, Valid: true}, ArtistIDs: []int64{artist.ID},
				Removed: removed, ArtistBlacklisted: &blacklisted,
			})
			check(t, err)
		}
		addPlay(f.owner, shared, -2*time.Minute, 60000, false, false)
		addPlay(f.owner, shared, 2*time.Minute, 45000, false, false)
		addPlay(f.owner, ownerOnly, 3*time.Minute, 300000, false, false)
		addPlay(f.owner, shared, 4*time.Minute, 72000, false, true)
		addPlay(f.owner, shared, 5*time.Minute, 90000, true, false)
		addPlay(f.peer, shared, time.Minute, 17000, false, false)
		addPlay(f.peer, peerOnly, 2*time.Minute, 20000, false, false)
		return nil
	}))
	sessions := session.NewManager(sessionStore{db}, false)
	f.cookie, err = sessions.Issue(ctx, f.owner, time.Now())
	check(t, err)
	f.handler, err = httpserver.New(httpserver.Config{
		PublicURL:  &url.URL{Scheme: "http", Host: "stats.example"},
		Repository: struct{ httpserver.Repository }{},
		Sessions:   sessions, Assets: fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
		RegisterRPC: func(rpc *connect.Server, requireUser func(context.Context) (int64, error)) {
			yourspotifyv1connect.RegisterStatisticsServiceHandler(rpc, New(db, requireUser, append([]Option{WithInstanceTimezone(time.UTC)}, options...)...))
		},
	})
	check(t, err)
	return f
}

type sessionStore struct {
	db *storage.Store
}

func (s sessionStore) InsertSession(ctx context.Context, digest [32]byte, userID int64, expires time.Time) error {
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		return tx.CreateSession(ctx, storedb.CreateSessionParams{
			TokenHash: digest[:], UserID: userID, ExpiresAtMS: expires.UnixMilli(),
		})
	})
}

func (s sessionStore) SessionUserID(ctx context.Context, digest [32]byte, now time.Time) (int64, error) {
	user, err := s.db.Read().GetSessionUser(ctx, storedb.GetSessionUserParams{TokenHash: digest[:], NowMS: now.UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return user.ID, err
}

func (s sessionStore) DeleteSession(ctx context.Context, digest [32]byte) error {
	return s.db.Write(ctx, func(tx *storage.Tx) error { return tx.DeleteSession(ctx, digest[:]) })
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f fixture) post(t *testing.T, procedure, body string, signedIn bool, tokens ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api"+procedure, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	for _, token := range tokens {
		req.Header.Add(ShareTokenHeader, token)
	}
	if signedIn {
		req.AddCookie(f.cookie)
	}
	out := httptest.NewRecorder()
	f.handler.ServeHTTP(out, req)
	return out
}

func decode(t *testing.T, response *httptest.ResponseRecorder, message proto.Message) {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body)
	}
	check(t, protojson.Unmarshal(response.Body.Bytes(), message))
}

func wantStatus(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d, body = %s", response.Code, status, response.Body)
	}
}

func TestListeningResponses(t *testing.T) {
	f := testFixture(t)
	var overview yourspotifyv1.GetOverviewResponse
	decode(t, f.post(t, statsPath+"GetOverview", `{"period":{"end":"2024-01-02T06:00:00Z"}}`, true), &overview)
	if overview.Timezone != "America/New_York" || overview.Total.GetListens() != 3 || overview.Total.GetDurationMs() != 405000 ||
		overview.DistinctTracks != 2 || overview.DistinctAlbums != 1 || overview.DistinctArtists != 1 ||
		overview.CurrentStreak != 2 || overview.LongestStreak != 2 {
		t.Fatalf("overview = %s", &overview)
	}
	if len(overview.Days) != 2 || overview.Days[0].Date != "2024-01-01" || overview.Days[1].Total.GetDurationMs() != 345000 ||
		len(overview.Heatmap) != 2 || overview.Heatmap[0].Weekday != 1 || overview.Heatmap[0].Hour != 23 {
		t.Fatalf("overview calendar = %s", &overview)
	}
	if len(overview.Sessions) != 1 || overview.Sessions[0].Start.AsTime().Format(time.RFC3339) != "2024-01-02T04:58:00Z" ||
		overview.Sessions[0].End.AsTime().Format(time.RFC3339) != "2024-01-02T05:08:00Z" ||
		!proto.Equal(overview.Sessions[0].Total, overview.Total) {
		t.Fatalf("sessions = %v", overview.Sessions)
	}

	var top yourspotifyv1.GetTopResponse
	decode(t, f.post(t, statsPath+"GetTop", `{"kind":"CATALOG_KIND_TRACK"}`, true), &top)
	if len(top.Items) != 1 || top.Items[0].Id != "owner-only" || top.Items[0].Score != 300000 ||
		top.Items[0].Subtitle != "Artist" || top.Items[0].ImageUrl != "https://img.example/album" ||
		top.GetNextOffset() != 1 {
		t.Fatalf("default top = %s", &top)
	}
	decode(t, f.post(t, statsPath+"GetTop", `{"kind":1,"offset":1}`, true), &top)
	if len(top.Items) != 1 || top.Items[0].Id != "shared" || top.NextOffset != nil {
		t.Fatalf("last page = %s", &top)
	}
	decode(t, f.post(t, statsPath+"GetTop", `{"kind":1,"metric":1,"limit":2}`, true), &top)
	if len(top.Items) != 2 || top.Items[0].Id != "shared" || top.Items[0].Score != 2 || top.Items[0].Total.GetDurationMs() != 105000 {
		t.Fatalf("top by listens = %s", &top)
	}

	var detail yourspotifyv1.GetItemResponse
	decode(t, f.post(t, statsPath+"GetItem", `{"kind":3,"id":"artist"}`, false, shareKey), &detail)
	if detail.Item.GetImageUrl() != "https://img.example/artist" || detail.Item.Total.GetListens() != 4 ||
		detail.Item.Total.GetDurationMs() != 477000 || len(detail.Days) != 2 || detail.Days[1].Total.GetListens() != 3 ||
		len(detail.RelatedTracks) != 2 || detail.RelatedTracks[0].Id != "shared" ||
		detail.FirstPlayedAt.AsTime().Format(time.RFC3339) != "2024-01-02T04:58:00Z" ||
		detail.LastPlayedAt.AsTime().Format(time.RFC3339) != "2024-01-02T05:04:00Z" {
		t.Fatalf("detail = %s", &detail)
	}
	decode(t, f.post(t, statsPath+"GetItem", `{"kind":1,"id":"shared","period":{"start":"2024-01-02T04:58:00Z","end":"2024-01-02T05:04:00Z"}}`, true), &detail)
	if detail.Item.Total.GetListens() != 1 || len(detail.Days) != 1 || detail.Days[0].Date != "2024-01-02" {
		t.Fatalf("exclusive detail period = %s", &detail)
	}
	wantStatus(t, f.post(t, statsPath+"GetItem", `{"kind":1,"id":"missing"}`, true), http.StatusNotFound)
	wantStatus(t, f.post(t, statsPath+"GetTop", `{"kind":99}`, true), http.StatusBadRequest)
	wantStatus(t, f.post(t, statsPath+"GetTop", `{"kind":1,"metric":99}`, true), http.StatusBadRequest)
	wantStatus(t, f.post(t, statsPath+"GetOverview", `{"period":{"start":"2024-02-01T00:00:00Z","end":"2024-01-01T00:00:00Z"}}`, true), http.StatusBadRequest)
}

func TestShareTokensAndCollaborativePolicy(t *testing.T) {
	f := testFixture(t)
	wantStatus(t, f.post(t, statsPath+"GetShareInfo", "{}", true), http.StatusUnauthorized)
	var calendar yourspotifyv1.GetShareInfoResponse
	decode(t, f.post(t, statsPath+"GetShareInfo", "{}", false, "peer-share-secret"), &calendar)
	if calendar.Timezone != "UTC" || calendar.WeekStartsOn == nil || *calendar.WeekStartsOn != 1 {
		t.Fatalf("shared calendar = %s", &calendar)
	}
	wantStatus(t, f.post(t, statsPath+"GetOverview", "{}", false), http.StatusUnauthorized)
	wantStatus(t, f.post(t, statsPath+"GetOverview", "{}", true, "wrong-token"), http.StatusUnauthorized)
	wantStatus(t, f.post(t, statsPath+"GetOverview", "{}", false, shareKey, shareKey), http.StatusUnauthorized)
	wantStatus(t, f.post(t, statsPath+"GetItem", `{"kind":1,"id":"peer-only"}`, false, shareKey), http.StatusNotFound)
	wantStatus(t, f.post(t, "/yourspotify.v1.HistoryService/RemoveListens", `{"listenIds":["1"]}`, false, shareKey), http.StatusUnauthorized)

	var overview yourspotifyv1.GetOverviewResponse
	decode(t, f.post(t, statsPath+"GetOverview", "{}", true, "peer-share-secret"), &overview)
	if overview.Timezone != "UTC" || overview.Total.GetListens() != 2 || overview.Total.GetDurationMs() != 37000 {
		t.Fatalf("shared overview = %s", &overview)
	}

	peerID := strconv.FormatInt(f.peer, 10)
	// Including the caller or listing a peer twice must not change the score.
	ids := strconv.FormatInt(f.owner, 10) + `","` + peerID + `","` + peerID
	body := `{"kind":1,"userIds":["` + ids + `"]}`
	wantStatus(t, f.post(t, statsPath+"ListCollaborators", "{}", false, shareKey), http.StatusUnauthorized)
	wantStatus(t, f.post(t, statsPath+"GetCollaborativeTop", body, false, shareKey), http.StatusUnauthorized)
	wantStatus(t, f.post(t, statsPath+"GetCollaborativeTop", `{"kind":1,"userIds":["999999"]}`, true), http.StatusBadRequest)
	var collaborators yourspotifyv1.ListCollaboratorsResponse
	response := f.post(t, statsPath+"ListCollaborators", "{}", true)
	decode(t, response, &collaborators)
	if len(collaborators.Collaborators) != 1 || collaborators.Collaborators[0].Id != peerID ||
		collaborators.Collaborators[0].DisplayName != "Peer" ||
		collaborators.Collaborators[0].ImageUrl != "https://i.scdn.co/image/peer" {
		t.Fatalf("collaborators = %s", &collaborators)
	}
	var top yourspotifyv1.GetCollaborativeTopResponse
	decode(t, f.post(t, statsPath+"GetCollaborativeTop", body, true), &top)
	if len(top.Items) != 3 || top.Items[0].Id != "shared" || top.Items[0].Total.GetListens() != 3 ||
		top.Items[0].Total.GetDurationMs() != 122000 || math.Abs(top.Items[0].Score-7.0/12.0) > 1e-12 {
		t.Fatalf("average affinity top = %s", &top)
	}
	ownerID := strconv.FormatInt(f.owner, 10)
	if listeners := top.Items[0].Listeners; top.SharedCount != 1 || len(listeners) != 2 ||
		listeners[0].UserId != ownerID || listeners[1].UserId != peerID ||
		listeners[0].Listens+listeners[1].Listens != 3 || listeners[0].Listens == 0 || listeners[1].Listens == 0 ||
		math.Abs((listeners[0].Share+listeners[1].Share)/2-top.Items[0].Score) > 1e-12 {
		t.Fatalf("affinity listeners = %s", &top)
	}
	minimum := `{"kind":1,"userIds":["` + peerID + `"],"useMinimum":true,"limit":1}`
	decode(t, f.post(t, statsPath+"GetCollaborativeTop", minimum, true), &top)
	if len(top.Items) != 1 || top.Items[0].Id != "shared" || top.Items[0].Score != .5 {
		t.Fatalf("minimum affinity top = %s", &top)
	}

	check(t, f.db.Write(t.Context(), func(tx *storage.Tx) error {
		if err := tx.SetUserShareToken(t.Context(), storedb.SetUserShareTokenParams{ID: f.owner}); err != nil {
			return err
		}
		return tx.PutInstanceSettings(t.Context(), storedb.PutInstanceSettingsParams{SpotifyDailyBudget: 4500})
	}))
	wantStatus(t, f.post(t, statsPath+"GetOverview", "{}", false, shareKey), http.StatusUnauthorized)
	wantStatus(t, f.post(t, statsPath+"ListCollaborators", "{}", true), http.StatusForbidden)
	wantStatus(t, f.post(t, statsPath+"GetCollaborativeTop", body, true), http.StatusForbidden)
}
