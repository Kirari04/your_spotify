package spotifydb

import (
	"database/sql"
	"testing"
	"time"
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
