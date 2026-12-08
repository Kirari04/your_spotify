package storedb

import (
	"database/sql"
	"math"
	"os"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestStatsQueryPlans(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	migration, err := os.ReadFile("../migrations/00001_storage.sql")
	if err != nil {
		t.Fatal(err)
	}
	schema, _, _ := strings.Cut(string(migration), "-- +goose Down")
	if _, err := db.ExecContext(ctx, schema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
        INSERT INTO albums (id, spotify_id, name, cover_url) VALUES (1, 'release', 'Album', '');
        INSERT INTO artists (id, spotify_id, name) VALUES (1, 'artist', 'Artist');
        WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i < 10)
        INSERT INTO users (id, spotify_id, display_name) SELECT i, 'u' || i, 'User ' || i FROM n;
        WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i < 200)
        INSERT INTO tracks (id, spotify_id, name, album_id, duration_ms) SELECT i, 't' || i, 'Song ' || i, 1, 120000 FROM n;
        WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM n WHERE i < 19999)
        INSERT INTO listens (user_id, track_id, original_track_id, album_id, primary_artist_id, played_at_ms,
                             duration_ms, removed, artist_blacklisted)
        SELECT i / 2000 + 1, i % 200 + 1, i % 200 + 1, 1, 1, i * 120000,
               120000, i % 21 = 0, i % 43 = 0 FROM n;
        INSERT INTO listen_artists SELECT id, 0, 1 FROM listens;
        ANALYZE;`); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name      string
		query     string
		args      []any
		want      []string
		avoidSort bool
	}{
		{
			"stream", streamVisibleStatsListens, []any{1, 0, math.MaxInt64},
			[]string{"listens_visible_history (user_id=? AND played_at_ms>? AND played_at_ms<?)"}, true,
		},
		{
			"session replay", listStatsSessionListens, []any{1, 0, 1000000},
			[]string{"listens_visible_history (user_id=? AND played_at_ms>? AND played_at_ms<?)"}, true,
		},
		{
			"date endpoints", getVisibleStatsDateRange, []any{1, 0, math.MaxInt64},
			[]string{"listens_visible_history (user_id=? AND played_at_ms>? AND played_at_ms<?)"}, true,
		},
		{
			"top", listStatsTopItems, []any{"song", 0, 10, "duration", 1, 0, math.MaxInt64},
			[]string{"listens_visible_history (user_id=? AND played_at_ms>? AND played_at_ms<?)"}, false,
		},
		{
			"collaborative", listStatsCollaborativeCounts, []any{"artist", 1, 0, math.MaxInt64},
			[]string{"listens_visible_history (user_id=? AND played_at_ms>? AND played_at_ms<?)"}, false,
		},
		{
			"recent song", listStatsRecentSongListens, []any{1, 1, 0, math.MaxInt64},
			[]string{"listens_duplicate_lookup (user_id=? AND track_id=? AND played_at_ms>? AND played_at_ms<?)"}, true,
		},
		{
			"artist detail", getStatsDetailCounts, []any{1, 1, math.MinInt64, math.MaxInt64, 0, math.MaxInt64, "artist"},
			[]string{"listens_duplicate_lookup (user_id=?", "SEARCH listen_artists USING PRIMARY KEY (listen_id=?)"}, false,
		},
		{
			"detail ranks", listStatsDetailRank, []any{"song", 1, 0, math.MaxInt64, 1},
			[]string{"listens_duplicate_lookup (user_id=?"}, false,
		},
		{
			"other releases", listStatsAlbumElsewhere, []any{1, 1, 0, math.MaxInt64},
			[]string{"listens_duplicate_lookup (user_id=? AND track_id=? AND played_at_ms>? AND played_at_ms<?)"}, false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+test.query, test.args...)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var steps []string
			for rows.Next() {
				var node, parent, reserved int
				var step string
				if err := rows.Scan(&node, &parent, &reserved, &step); err != nil {
					t.Fatal(err)
				}
				steps = append(steps, step)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			plan := strings.Join(steps, "\n")
			t.Log(plan)
			for _, needle := range test.want {
				if !strings.Contains(plan, needle) {
					t.Errorf("plan did not use %q", needle)
				}
			}
			if test.avoidSort && strings.Contains(plan, "B-TREE FOR ORDER BY") {
				t.Error("plan sorted a query already ordered by its index")
			}
		})
	}
}
