package storedb

import (
	"database/sql"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

func statsPlanDatabase(t *testing.T) (*sql.DB, *goose.Provider) {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, os.DirFS("../migrations"))
	if err != nil {
		t.Fatal(err)
	}
	return db, provider
}

type statsPlan struct {
	name      string
	query     string
	args      []any
	want      []string
	avoidSort bool
}

func (p statsPlan) check(t *testing.T, db *sql.DB) {
	t.Helper()
	p.checkPage(t, db, 0)
}

// checkPage allows pageSorts sorts of an already bounded page despite avoidSort.
func (p statsPlan) checkPage(t *testing.T, db *sql.DB, pageSorts int) {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+p.query, p.args...)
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
	for _, needle := range p.want {
		if !strings.Contains(plan, needle) {
			t.Errorf("plan did not use %q", needle)
		}
	}
	if p.avoidSort && strings.Count(plan, "B-TREE FOR ORDER BY") > pageSorts {
		t.Error("plan sorted a query already ordered by its index")
	}
}

func TestStatsQueryPlans(t *testing.T) {
	fixture, err := os.ReadFile("testdata/stats_history.sql")
	if err != nil {
		t.Fatal(err)
	}
	sizes := []int{160_000, 630_000}
	if testing.Short() {
		sizes = []int{16_000}
	}
	for _, size := range sizes {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ctx := t.Context()
			db, provider := statsPlanDatabase(t)
			if _, err := provider.Up(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, string(fixture), size); err != nil {
				t.Fatal(err)
			}
			var plays int
			if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM listens").Scan(&plays); err != nil || plays != size {
				t.Fatalf("fixture has %d plays, want %d (error %v)", plays, size, err)
			}

			const userPeriod = "(user_id=? AND played_at_ms>? AND played_at_ms<?)"
			const visible = "listens_visible_history (user_id=? AND played_at_ms>? AND played_at_ms<?)"
			const song = "listens_duplicate_lookup (user_id=? AND track_id=? AND played_at_ms>? AND played_at_ms<?)"
			const album = "listens_album_detail_history (user_id=? AND album_id=? AND played_at_ms>? AND played_at_ms<?)"
			const artist = "listen_artists_detail_history (user_id=? AND artist_id=? AND played_at_ms>? AND played_at_ms<?)"
			// Credited artists come from each listen's credits, and repeated
			// credits are found among the listen's earlier positions.
			credits := []string{userPeriod, "SEARCH credit USING PRIMARY KEY (listen_id=?)",
				"SEARCH earlier USING PRIMARY KEY (listen_id=? AND position<?)"}
			for _, test := range []statsPlan{
				{"stream", streamVisibleStatsListens, []any{1, 0, math.MaxInt64}, []string{visible}, true},
				{"session replay", listStatsSessionListens, []any{1, 1609459200000, 1609460200000}, []string{visible}, true},
				{"date endpoints", getVisibleStatsDateRange, []any{1, 0, math.MaxInt64}, []string{visible}, true},
				{"top", listStatsTopItems, []any{"song", 0, 10, "duration", 1, 0, math.MaxInt64}, []string{userPeriod}, false},
				{"collaborative", listStatsCollaborativeCounts, []any{"artist", 1, 0, math.MaxInt64}, []string{userPeriod}, false},
				{"detail ranks", listStatsDetailRank, []any{"song", 1, 0, math.MaxInt64, 414},
					[]string{userPeriod}, false},
				{"top artists", listStatsTopItems, []any{"artist", 0, 10, "number", 1, 0, math.MaxInt64}, append([]string{visible}, credits...), false},
				{"artist detail ranks", listStatsDetailRank, []any{"artist", 1, 0, math.MaxInt64, 42}, credits, false},
				{"other releases", listStatsAlbumElsewhere, []any{42, 1, 0, math.MaxInt64, "[]"}, []string{"tracks_album_detail (album_id=?)", album, song}, false},
			} {
				t.Run(test.name, func(t *testing.T) { test.check(t, db) })
			}

			// Artists also seek the plays that record them as primary artist.
			const primary = "listens_by_primary_artist (user_id=? AND primary_artist_id=? AND played_at_ms>? AND played_at_ms<?)"
			for _, target := range []struct {
				kind string
				id   int64
				want []string
				// Artist pages merge credited and primary plays, sorting at
				// most twice the page size after both seeks.
				pageSorts int
			}{
				{"song", 414, []string{song}, 0},
				{"album", 42, []string{album}, 0},
				{"artist", 42, []string{artist, primary, "SEARCH l USING INTEGER PRIMARY KEY (rowid=?)"}, 1},
			} {
				t.Run(target.kind, func(t *testing.T) {
					scope := StatsDetailScope{Kind: target.kind}
					selection, err := scope.selection()
					if err != nil {
						t.Fatal(err)
					}
					oldest, err := scope.playbackQuery(true)
					if err != nil {
						t.Fatal(err)
					}
					newest, err := scope.playbackQuery(false)
					if err != nil {
						t.Fatal(err)
					}
					args := []any{1, target.id, 0, math.MaxInt64}
					for _, test := range []statsPlan{
						{"totals", statsDetailCounts + selection, args, target.want, false},
						{"calendar", streamStatsDetailListens + selection, args, target.want, false},
						{"groups", statsDetailGroupsStart + selection + statsDetailGroupsEnd, append(args, "album", 10), target.want, false},
						{"oldest", oldest, append(args, 1), target.want, true},
						{"newest", newest, append(args, 11), target.want, true},
					} {
						t.Run(test.name, func(t *testing.T) { test.checkPage(t, db, target.pageSorts) })
					}
				})
			}
		})
	}
}

func TestArtistDetailHistoryMigration(t *testing.T) {
	ctx := t.Context()
	db, provider := statsPlanDatabase(t)
	if _, err := provider.UpTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	exec := func(statement string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	exec(`
        INSERT INTO users (id, spotify_id, display_name) VALUES (1, 'one', 'One'), (2, 'two', 'Two');
        INSERT INTO artists (id, spotify_id, name) VALUES (1, 'lead', 'Lead'), (2, 'feature', 'Feature');
        INSERT INTO tracks (id, spotify_id, name, duration_ms) VALUES (1, 'song', 'Song', 120000);
        INSERT INTO listens (id, user_id, track_id, original_track_id, primary_artist_id, played_at_ms, duration_ms)
        VALUES (1, 1, 1, 1, 1, 1000, 120000);
        INSERT INTO listen_artists (listen_id, position, artist_id) VALUES (1, 0, 1), (1, 1, 2), (1, 2, 2);
    `)
	if _, err := provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	q := New(db)
	check := func(userID, timestamp, want int64) {
		t.Helper()
		row, err := q.GetStatsDetailCounts(ctx, StatsDetailScope{
			UserID: userID, FirstMS: timestamp, LastMS: timestamp, Kind: "artist", ItemID: 2,
		})
		if err != nil || row.Plays != want {
			t.Fatalf("artist counts for user %d at %d = %+v, want %d plays (error %v)", userID, timestamp, row, want, err)
		}
	}
	check(1, 1000, 1)
	exec("UPDATE listens SET user_id = 2, played_at_ms = 2000, artist_blacklisted = TRUE WHERE id = 1")
	check(1, 1000, 0)
	check(2, 2000, 1)
	exec("UPDATE listens SET removed = TRUE WHERE id = 1")
	check(2, 2000, 0)
	exec("UPDATE listens SET removed = FALSE WHERE id = 1")
	check(2, 2000, 1)
	credits, err := q.ListListenArtists(ctx, []int64{1})
	if err != nil || len(credits) != 3 || credits[0].SpotifyID != "lead" ||
		credits[1].SpotifyID != "feature" || credits[2].SpotifyID != "feature" {
		t.Fatalf("ordered credits = %+v, error %v", credits, err)
	}
}
