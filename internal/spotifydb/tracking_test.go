package spotifydb

import (
	"database/sql"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func TestTrackingGapStart(t *testing.T) {
	hour := time.Hour.Milliseconds()
	at := 100 * hour
	valid := func(ms int64) sql.NullInt64 { return sql.NullInt64{Int64: ms, Valid: true} }
	tests := []struct {
		name                     string
		lastChecked, previousEnd sql.NullInt64
		want                     int64
	}{
		{"no history", sql.NullInt64{}, sql.NullInt64{}, at},
		{"recent check", valid(at - hour + 1), sql.NullInt64{}, at},
		{"check an hour ago", valid(at - hour), sql.NullInt64{}, at - hour},
		{"after the previous interruption", valid(at - 3*hour), valid(at - 2*hour), at - 2*hour},
		{"previous interruption ends later", valid(at - 3*hour), valid(at + hour), at},
	}
	for _, tt := range tests {
		if got := trackingGapStart(at, tt.lastChecked, tt.previousEnd); got != tt.want {
			t.Errorf("%s: start %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestInFlightCheckCannotCloseBackdatedAuthorizationInterruption(t *testing.T) {
	db, _, _ := testStore(t)
	ctx := t.Context()
	start := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		account, err := tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "tracking-rejection"})
		if err != nil {
			return err
		}
		id := account.ID
		check(t, recordTrackingCheck(ctx, tx, id, start, start))

		inFlight := start.Add(2 * time.Hour)
		rejection := inFlight.Add(time.Minute)
		check(t, startAuthorizationInterruption(ctx, tx, id, rejection))
		check(t, recordTrackingCheck(ctx, tx, id, inFlight, rejection.Add(time.Minute)))
		gap, err := tx.LatestSpotifyTrackingInterruption(ctx, id)
		check(t, err)
		if gap.StartedAtMS != start.UnixMilli() || gap.EndedAtMS.Valid {
			t.Fatalf("outdated check closed the backdated interruption: %+v", gap)
		}

		afterFirst := rejection.Add(3 * time.Minute)
		secondRejection := afterFirst.Add(time.Minute)
		check(t, startAuthorizationInterruption(ctx, tx, id, secondRejection))
		check(t, recordTrackingCheck(ctx, tx, id, afterFirst, secondRejection.Add(time.Minute)))
		stillOpen, err := tx.LatestSpotifyTrackingInterruption(ctx, id)
		check(t, err)
		if stillOpen != gap {
			t.Fatalf("second rejection changed the open interruption: %+v", stillOpen)
		}
		resumed := secondRejection.Add(2 * time.Minute)
		check(t, recordTrackingCheck(ctx, tx, id, resumed, resumed))
		resolved, err := tx.LatestSpotifyTrackingInterruption(ctx, id)
		check(t, err)
		if resolved.ID != gap.ID || resolved.EndedAtMS != optionalTime(resumed) {
			t.Fatalf("first current check failed to resolve the interruption: %+v", resolved)
		}
		return nil
	}))
}
