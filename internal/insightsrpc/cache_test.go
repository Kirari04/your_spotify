package insightsrpc

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage"
)

func TestInsightCacheTracksOwnerSnapshotAndClock(t *testing.T) {
	f := fixture(t)
	ctx := t.Context()
	now := f.svc.now()
	f.svc.now = func() time.Time { return now }
	owner := int64(1)
	f.svc.requireUser = func(context.Context) (int64, error) { return owner, nil }
	f.play(t, 1, 1, 1, 1, now.Add(-time.Hour), 45000, false, false, false)
	input := &v1.GetHabitsRequest{}
	get := func(want uint64, entries int) *v1.GetHabitsResponse {
		t.Helper()
		out, err := f.svc.GetHabits(ctx, input)
		must(t, err)
		if got := out.GetOverview().GetTotal().GetListens(); got != want {
			t.Fatalf("habit play count = %d, want %d", got, want)
		}
		if got := len(f.svc.cache.entries); got != entries {
			t.Fatalf("cached responses = %d, want %d", got, entries)
		}
		return out
	}
	get(1, 1).Overview.Total.Listens = 999
	get(1, 1) // Cached copies cannot be mutated by a consumer.
	f.play(t, 2, 1, 1, 1, now.Add(-time.Hour), 45000, false, false, false)
	get(1, 1) // The other owner's import does not evict this result.
	must(t, f.svc.db.Write(ctx, func(tx *storage.Tx) error {
		return tx.ReplaceTrackArtists(ctx, 1, []int64{1})
	}))
	get(1, 1) // Polling the same credits does not change the catalog version.
	_, err := f.db.ExecContext(ctx, "UPDATE listens SET removed = TRUE WHERE user_id = 1")
	must(t, err)
	get(0, 2)

	f.play(t, 1, 2, 1, 2, now.Add(-2*time.Hour), 45000, false, false, false)
	get(1, 3)
	_, err = f.db.ExecContext(ctx, "UPDATE tracks SET name = 'Renamed' WHERE id = 2")
	must(t, err)
	if got := get(1, 4).GetDayParts()[0].GetTracks()[0].GetName(); got != "Renamed" {
		t.Fatalf("cached track name = %q", got)
	}
	_, err = f.db.ExecContext(ctx, "UPDATE user_settings SET timezone = 'UTC' WHERE user_id = 1")
	must(t, err)
	if got := get(1, 5).GetOverview().GetTimezone(); got != "UTC" {
		t.Fatalf("cached timezone = %q", got)
	}
	now = now.Add(insightClockWindow)
	get(1, 6)
	owner = 2
	get(1, 7)
}

func TestInsightCacheCoalescesAndCancelsWaiters(t *testing.T) {
	f := fixture(t)
	ctx := t.Context()
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	req := &v1.GetStoryRequest{}
	go func() {
		_, err := readInsight(ctx, f.svc, "fixture", req, func(s snapshot) (*v1.GetStoryResponse, error) {
			close(entered)
			select {
			case <-release:
				return &v1.GetStoryResponse{Timezone: "fixture"}, nil
			case <-s.ctx.Done():
				return nil, s.ctx.Err()
			}
		})
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("leader ended early: %v", err)
	case <-time.After(time.Second):
		t.Fatal("leader did not start")
	}
	short, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	_, err := readInsight(short, f.svc, "fixture", req, func(snapshot) (*v1.GetStoryResponse, error) {
		t.Error("identical request ran a second build")
		return &v1.GetStoryResponse{}, nil
	})
	if connect.CodeOf(err) != connect.CodeDeadlineExceeded {
		t.Fatalf("identical request returned %v", err)
	}
	close(release)
	must(t, <-done)
	out, err := readInsight(ctx, f.svc, "fixture", req, func(snapshot) (*v1.GetStoryResponse, error) {
		t.Error("completed request was rebuilt")
		return &v1.GetStoryResponse{}, nil
	})
	must(t, err)
	if out.Timezone != "fixture" {
		t.Fatalf("coalesced result = %v", out)
	}
}
