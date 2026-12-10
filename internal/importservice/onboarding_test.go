package importservice

import (
	"database/sql"
	"errors"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

// The post-import welcome starts only after the first finished import that
// adds visible plays. Empty, duplicate-only and hidden-only imports keep the
// account eligible, and later imports never restart it.
func TestFirstImportWithVisiblePlaysStartsWelcome(t *testing.T) {
	s, _, alice, bob := fixture(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/v1/search":
			return response(http.StatusOK, `{"tracks":{"items":[`+track+`]}}`), nil
		case "/v1/artists/first", "/v1/artists/second":
			return response(http.StatusNotFound, "{}"), nil
		default:
			return nil, errors.New("unexpected synthetic Spotify request")
		}
	})
	ctx := t.Context()
	setCredentials(t, s.db, bob.ID, "synthetic-bob")
	state := func(owner int64) storedb.AccountOnboarding {
		t.Helper()
		row, err := s.db.Read().GetAccountOnboarding(ctx, owner)
		if errors.Is(err, sql.ErrNoRows) {
			return storedb.AccountOnboarding{UserID: owner, HistoryReadyState: "eligible"}
		}
		must(t, err)
		return row
	}

	empty := upload(t, s, alice.ID, historyimport.Privacy, "[]")
	runOne(t, s)
	status(t, s, alice.ID, empty.ID, StatusDone)
	if got := state(alice.ID); got.HistoryReadyState != "eligible" {
		t.Fatalf("empty import started the welcome: %+v", got)
	}

	first := upload(t, s, alice.ID, historyimport.Privacy, privacyPlay)
	runOne(t, s)
	status(t, s, alice.ID, first.ID, StatusDone)
	got := state(alice.ID)
	played := time.Date(2024, 1, 2, 12, 45, 0, 0, time.UTC).Add(-40 * time.Second)
	if got.HistoryReadyState != "pending" || got.HistoryReadyAdded.Int64 != 1 || !got.HistoryReadyAtMS.Valid ||
		got.HistoryReadyOldestMS.Int64 > played.Add(time.Minute).UnixMilli() || got.HistoryReadyOldestMS.Int64 < played.Add(-time.Minute).UnixMilli() {
		t.Fatalf("first import with plays: %+v", got)
	}

	// The same play again is a duplicate and leaves the recorded payoff alone.
	again := upload(t, s, alice.ID, historyimport.Privacy, privacyPlay)
	runOne(t, s)
	status(t, s, alice.ID, again.ID, StatusDone)
	if after := state(alice.ID); after != got {
		t.Fatalf("duplicate import changed the welcome: %+v", after)
	}

	// Plays by a blacklisted artist are hidden and do not count.
	must(t, s.db.Write(ctx, func(tx *storage.Tx) error {
		artist, err := tx.GetArtistBySpotifyID(ctx, "first")
		if err != nil {
			return err
		}
		return tx.AddBlacklistedArtist(ctx, storedb.AddBlacklistedArtistParams{UserID: bob.ID, ArtistID: artist.ID})
	}))
	hidden := upload(t, s, bob.ID, historyimport.Privacy, privacyPlay)
	runOne(t, s)
	status(t, s, bob.ID, hidden.ID, StatusDone)
	if got := state(bob.ID); got.HistoryReadyState != "eligible" {
		t.Fatalf("hidden plays started the welcome: %+v", got)
	}
}

// The welcome counts the plays still visible when the import finishes. A
// play removed while the import waited for a retry no longer counts, and the
// tracked plays survive the wait and a restart.
func TestWelcomeCountsPlaysVisibleWhenTheImportFinishes(t *testing.T) {
	const other = `{"id":"other","type":"track","name":"C D","duration_ms":90000,"artists":[{"id":"first","name":"First"}],"album":{"id":"album","name":"Release","images":[{"url":"https://example.test/cover.png"}],"artists":[{"id":"first","name":"First"}]},"external_ids":{"isrc":"ab-cde-24-00002"}}`
	var unavailable atomic.Bool
	unavailable.Store(true)
	s, client, alice, _ := fixture(t, func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Path == "/v1/search" && strings.Contains(req.URL.Query().Get("q"), "C D"):
			if unavailable.Load() {
				return response(http.StatusServiceUnavailable, "synthetic"), nil
			}
			return response(http.StatusOK, `{"tracks":{"items":[`+other+`]}}`), nil
		case req.URL.Path == "/v1/search":
			return response(http.StatusOK, `{"tracks":{"items":[`+track+`]}}`), nil
		case strings.HasPrefix(req.URL.Path, "/v1/artists/"):
			return response(http.StatusNotFound, "{}"), nil
		default:
			return nil, errors.New("unexpected synthetic Spotify request")
		}
	})
	ctx := t.Context()
	row := upload(t, s, alice.ID, historyimport.Privacy, `[
		{"endTime":"2014-01-02 12:45","artistName":"First","trackName":"A & B","msPlayed":40000},
		{"endTime":"2020-03-04 08:00","artistName":"First","trackName":"C D","msPlayed":40000}]`)
	runOne(t, s)
	waiting := status(t, s, alice.ID, row.ID, StatusWaiting)
	visible, err := s.db.Read().ListVisibleHistory(ctx, storedb.ListVisibleHistoryParams{
		UserID: alice.ID, FirstMS: math.MinInt64, LastMS: math.MaxInt64, BeforeMS: math.MaxInt64, BeforeID: math.MaxInt64, PageSize: 10,
	})
	must(t, err)
	if len(visible) != 1 {
		t.Fatalf("the interrupted import committed %d plays, want 1", len(visible))
	}
	if result, err := s.db.Read().GetImportJobVisibleListens(ctx, row.ID); err != nil || result.Added != 1 {
		t.Fatalf("tracked plays before removal = %+v, %v", result, err)
	}
	if _, err := s.db.SetListensRemoved(ctx, alice.ID, []int64{visible[0].ID}, true); err != nil {
		t.Fatal(err)
	}

	s = service(t, s.db, client, filepath.Dir(s.dir))
	must(t, s.recover(ctx))
	must(t, s.db.Write(ctx, func(tx *storage.Tx) error {
		meta, _ := jobMetadata(waiting)
		_, err := update(ctx, tx, waiting, StatusWaiting, meta, sql.NullInt64{Int64: 1, Valid: true})
		return err
	}))
	unavailable.Store(false)
	runOne(t, s)
	status(t, s, alice.ID, row.ID, StatusDone)
	got, err := s.db.Read().GetAccountOnboarding(ctx, alice.ID)
	must(t, err)
	oldest := time.Date(2020, 3, 4, 8, 0, 0, 0, time.UTC)
	if got.HistoryReadyState != "pending" || got.HistoryReadyAdded.Int64 != 1 ||
		got.HistoryReadyOldestMS.Int64 < oldest.Add(-time.Hour).UnixMilli() || got.HistoryReadyOldestMS.Int64 > oldest.UnixMilli() {
		t.Fatalf("welcome after a removal during the import: %+v", got)
	}
	if result, err := s.db.Read().GetImportJobVisibleListens(ctx, row.ID); err != nil || result.Added != 0 {
		t.Fatalf("finished import kept tracked plays: %+v, %v", result, err)
	}
}

// A removed import drops its tracked plays and never starts the welcome.
func TestRemovedImportDropsTrackedPlays(t *testing.T) {
	s, _, alice, _ := fixture(t, func(*http.Request) (*http.Response, error) {
		return response(http.StatusServiceUnavailable, "synthetic"), nil
	})
	ctx := t.Context()
	row := upload(t, s, alice.ID, historyimport.Privacy, privacyPlay)
	must(t, s.db.Write(ctx, func(tx *storage.Tx) error {
		track, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "tracked", Name: "Tracked", DurationMS: 1, MetadataJSON: "{}"})
		if err != nil {
			return err
		}
		id, err := tx.InsertListen(ctx, storage.ListenInput{
			UserID: alice.ID, OriginalTrackID: track.ID, PlayedAt: time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC), DurationMS: 1,
		})
		if err != nil {
			return err
		}
		return tx.TrackImportJobListen(ctx, storedb.TrackImportJobListenParams{JobID: row.ID, ListenID: id})
	}))
	runOne(t, s)
	status(t, s, alice.ID, row.ID, StatusWaiting)
	if result, err := s.db.Read().GetImportJobVisibleListens(ctx, row.ID); err != nil || result.Added != 1 {
		t.Fatalf("a retryable failure dropped tracked plays: %+v, %v", result, err)
	}
	_, err := s.Cleanup(ctx, alice.ID, row.ID)
	must(t, err)
	if result, err := s.db.Read().GetImportJobVisibleListens(ctx, row.ID); err != nil || result.Added != 0 {
		t.Fatalf("removed import kept tracked plays: %+v, %v", result, err)
	}
	if _, err := s.db.Read().GetAccountOnboarding(ctx, alice.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("removed import touched onboarding: %v", err)
	}
}
