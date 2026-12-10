package importservice

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func TestCompletedImportRetainsSeparateFileRangesEvenForDuplicates(t *testing.T) {
	s, _, alice, _ := fixture(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/v1/search" {
			return response(http.StatusOK, `{"tracks":{"items":[`+track+`]}}`), nil
		}
		return response(http.StatusNotFound, "{}"), nil
	})
	ctx := t.Context()
	first := time.Date(2024, 1, 2, 12, 45, 0, 0, time.UTC).UnixMilli()
	second := time.Date(2024, 3, 5, 12, 45, 0, 0, time.UTC).UnixMilli()
	must(t, s.db.Write(ctx, func(tx *storage.Tx) error {
		if err := tx.EnsureSpotifyTracking(ctx, storedb.EnsureSpotifyTrackingParams{
			UserID: alice.ID, RecordedSinceMS: first - 1,
		}); err != nil {
			return err
		}
		return tx.InsertSpotifyTrackingInterruption(ctx, storedb.InsertSpotifyTrackingInterruptionParams{
			UserID: alice.ID, Cause: "collection", StartedAtMS: first - 1,
		})
	}))
	for i := 1; i <= 2; i++ {
		job := upload(t, s, alice.ID, historyimport.Privacy, privacyPlay, strings.Replace(privacyPlay, "2024-01-02", "2024-03-05", 1))
		runOne(t, s)
		status(t, s, alice.ID, job.ID, StatusDone)
		ranges, err := s.db.Read().ListSpotifyTrackingImportRanges(ctx, alice.ID)
		must(t, err)
		if len(ranges) != i*2 {
			t.Fatalf("after %d completed imports got %d ranges, want %d", i, len(ranges), i*2)
		}
		for j, span := range ranges {
			played := first
			if j >= i {
				played = second
			}
			if span.FirstMS != played || span.LastMS != played {
				t.Fatalf("got range %+v, want one play at %d", span, played)
			}
		}
	}
}
