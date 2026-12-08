package storedb

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestCatalogSearchBackfillAndIndexes(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	exec := func(statement string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	migrate := func(path string) {
		t.Helper()
		migration, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(migration), "-- +goose Down")
		exec(up)
	}
	migrate("../migrations/00001_storage.sql")
	migrate("../migrations/00003_mongo_migration.sql")
	exec(`
INSERT INTO users (id, spotify_id, display_name) VALUES (1, 'user', 'Listener');
INSERT INTO artists (id, spotify_id, name) VALUES (1, 'artist', 'Backfilled Artist');
INSERT INTO albums (id, spotify_id, name, cover_url) VALUES (1, 'album', 'Backfilled Album', '');
INSERT INTO tracks (id, spotify_id, name, duration_ms) VALUES (1, 'track', 'Backfilled Track', 1000);
INSERT INTO listens (id, user_id, track_id, original_track_id, album_id, played_at_ms, duration_ms)
VALUES (1, 1, 1, 1, 1, 1000, 1000);
INSERT INTO listen_artists (listen_id, position, artist_id) VALUES (1, 0, 1);
`)
	migrate("../migrations/00009_catalog_search.sql")

	for _, ts := range []struct {
		query string
		index string
	}{
		{searchCatalogTracks, "listens_visible_by_track"},
		{searchCatalogAlbums, "listens_visible_by_album"},
		{searchCatalogArtists, "listen_artists_by_artist"},
	} {
		args := []any{`"backfilled"`, 1, "backfilled"}
		var id int
		if err := db.QueryRowContext(ctx, "SELECT id FROM ("+ts.query+")", args...).Scan(&id); err != nil || id != 1 {
			t.Errorf("backfilled match for %s: id %d, error %v", ts.index, id, err)
		}
		rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+ts.query, args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan strings.Builder
		for rows.Next() {
			var node, parent, reserved int
			var step string
			if err := rows.Scan(&node, &parent, &reserved, &step); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			plan.WriteString(step + "\n")
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(plan.String(), "VIRTUAL TABLE INDEX") || !strings.Contains(plan.String(), ts.index) {
			t.Errorf("expected FTS and %s in plan:\n%s", ts.index, plan.String())
		}
	}
}
