package accountrpc_test

import (
	"testing"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestTrackingImportRangesOnlyShowCompletedOverlapsForTheAccount(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	must(t, f.db.Write(ctx, func(tx *storage.Tx) error {
		if err := tx.EnsureSpotifyTracking(ctx, storedb.EnsureSpotifyTrackingParams{
			UserID: f.user, RecordedSinceMS: start.UnixMilli(),
		}); err != nil {
			return err
		}
		if err := tx.InsertSpotifyTrackingInterruption(ctx, storedb.InsertSpotifyTrackingInterruptionParams{
			UserID: f.user, Cause: "collection", StartedAtMS: start.UnixMilli(), EndedAtMS: nullInt(end.UnixMilli()),
		}); err != nil {
			return err
		}
		for _, fixture := range []struct {
			owner  int64
			status string
			after  time.Duration
		}{
			{f.user, "success", 0},
			{f.user, "success", 2 * time.Hour},
			{f.user, "progress", 10 * time.Minute},
			{f.admin, "success", 30 * time.Minute},
		} {
			job, err := tx.CreateImportJob(ctx, storedb.CreateImportJobParams{
				UserID: fixture.owner, Kind: "privacy", Status: fixture.status, MetadataJSON: "{}",
			})
			if err != nil {
				return err
			}
			if err := tx.PutHistoryImportSourceRange(ctx, storedb.PutHistoryImportSourceRangeParams{
				JobID: job.ID, FirstMS: start.Add(fixture.after).UnixMilli(), LastMS: end.Add(fixture.after).UnixMilli(),
			}); err != nil {
				return err
			}
		}
		return nil
	}))
	want := &v1.TrackingImportRange{FirstPlayAt: timestamppb.New(start), LastPlayAt: timestamppb.New(end)}
	check := func(status *v1.TrackingStatus) {
		t.Helper()
		if ranges := status.GetImportRanges(); len(ranges) != 1 {
			t.Fatalf("got %d relevant import ranges, want 1", len(ranges))
		} else {
			assertProto(t, ranges[0], want)
		}
	}
	prefs := new(v1.GetPreferencesResponse)
	rpc(t, f, userCookie, "GetPreferences", "{}", 200, prefs)
	check(prefs.GetTracking())
	list := new(v1.ListUsersResponse)
	rpc(t, f, adminCookie, "ListUsers", "{}", 200, list)
	check(list.GetUsers()[1].GetTracking())
}
