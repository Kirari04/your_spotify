package storage

import (
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3"
)

func TestGooseRebuildPreservesListenCredits(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	f := createFixture(t, db)
	id := insert(t, db, f.listen(time.Now()))

	var tableSQL string
	must(t, db.writer.QueryRowContext(ctx, "SELECT sql FROM sqlite_schema WHERE name = 'listens'").Scan(&tableSQL))
	replacement := strings.Replace(tableSQL, "CREATE TABLE listens", "CREATE TABLE new_listens", 1)
	// Credit triggers reference listens and need to be removed during the rename.
	triggers, err := db.writer.QueryContext(ctx, `
		SELECT name, sql FROM sqlite_schema WHERE tbl_name IN ('listens', 'listen_artists') AND type = 'trigger'
		ORDER BY name
	`)
	must(t, err)
	var rebuild, restoreTriggers []string
	for triggers.Next() {
		var name, statement string
		must(t, triggers.Scan(&name, &statement))
		rebuild = append(rebuild, fmt.Sprintf("DROP TRIGGER %q;", name))
		restoreTriggers = append(restoreTriggers, "-- +goose StatementBegin\n"+statement+";\n-- +goose StatementEnd")
	}
	must(t, triggers.Err())
	must(t, triggers.Close())

	rebuild = append(rebuild,
		"CREATE TEMP TABLE saved_listen_artists AS SELECT * FROM listen_artists;",
		replacement+";",
		"INSERT INTO new_listens SELECT * FROM listens;",
		"DROP TABLE listens;",
		"ALTER TABLE new_listens RENAME TO listens;",
		"INSERT INTO listen_artists SELECT * FROM saved_listen_artists;",
		"DROP TABLE saved_listen_artists;",
	)
	rebuild = append(rebuild, restoreTriggers...)
	indexes, err := db.writer.QueryContext(ctx, "SELECT sql FROM sqlite_schema WHERE tbl_name = 'listens' AND type = 'index'")
	must(t, err)
	defer indexes.Close()
	for indexes.Next() {
		var indexSQL string
		must(t, indexes.Scan(&indexSQL))
		rebuild = append(rebuild, indexSQL+";")
	}
	must(t, indexes.Err())

	var current int64
	must(t, db.writer.QueryRowContext(ctx, "SELECT MAX(version_id) FROM goose_db_version").Scan(&current))
	migration := "-- +goose Up\n" + strings.Join(rebuild, "\n") + "\n"
	provider, err := goose.NewProvider(goose.DialectSQLite3, db.writer, fstest.MapFS{
		fmt.Sprintf("%05d_rebuild_listens.sql", current+1): {Data: []byte(migration)},
	})
	must(t, err)
	results, err := provider.Up(ctx)
	must(t, err)
	if len(results) != 1 {
		t.Fatalf("applied %d test migrations, want one", len(results))
	}

	type credit struct{ listenID, position, artistID int64 }
	var got []credit
	rows, err := db.readers.QueryContext(ctx, "SELECT listen_id, position, artist_id FROM listen_artists ORDER BY listen_id, position")
	must(t, err)
	defer rows.Close()
	for rows.Next() {
		var row credit
		must(t, rows.Scan(&row.listenID, &row.position, &row.artistID))
		got = append(got, row)
	}
	must(t, rows.Err())
	want := []credit{{id, 0, f.artist}, {id, 1, f.guestArtist}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rebuilt listen credits = %v, want %v", got, want)
	}

	check, err := db.writer.QueryContext(ctx, "PRAGMA foreign_key_check")
	must(t, err)
	defer check.Close()
	if check.Next() {
		t.Fatal("foreign key violations after rebuilding listens")
	}
	must(t, check.Err())

	// Verify the child foreign key still cascades after the replacement.
	_, err = db.writer.ExecContext(ctx, "DELETE FROM listens WHERE id = ?", id)
	must(t, err)
	credits, err := db.Read().ListListenArtists(ctx, []int64{id})
	must(t, err)
	if len(credits) != 0 {
		t.Fatalf("deleting rebuilt listen left credits: %+v", credits)
	}
}

func TestAlbumTracklistMigrationRestoresLatestArchive(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	schema, err := fs.Sub(migrations, "migrations")
	must(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, db.writer, schema)
	must(t, err)
	_, err = provider.DownTo(ctx, 15)
	must(t, err)
	_, err = db.writer.ExecContext(ctx, `
		INSERT INTO albums (id, spotify_id, name, cover_url) VALUES (9, 'archive', 'Archived release', '');
		INSERT INTO mongo_source_records (collection, source_id, details_json, issues_json) VALUES
		  ('albumtracklists','late-id','{"AlbumID":"archive","FetchedAt":"2025-01-01T00:00:00Z","Entries":[{"TrackID":"old"}]}','[]'),
		  ('albumtracklists','early-id','{"AlbumID":"archive","FetchedAt":"2025-01-01T00:00:01.678Z","Entries":[{"TrackID":"new"},{"TrackID":"unplayed"}]}','[]'),
		  ('albumtracklists','unresolved','{"AlbumID":"missing","FetchedAt":"2025-01-01T00:00:02Z","Entries":[]}','[]');
	`)
	must(t, err)
	_, err = provider.Up(ctx)
	must(t, err)
	tracklist, err := db.Read().GetAlbumTracklist(ctx, 9)
	must(t, err)
	if tracklist.SourceID != "early-id" || tracklist.FetchedAtMS != 1735689601678 ||
		tracklist.EntriesJSON != `[{"TrackID":"new"},{"TrackID":"unplayed"}]` {
		t.Fatalf("recovered album tracklist = %+v", tracklist)
	}
}

func TestBlacklistUpdateUsesPrimaryArtistIndex(t *testing.T) {
	db, _ := openTestStore(t)
	var id, parent, unused int
	var detail string
	must(t, db.writer.QueryRowContext(t.Context(), `
		EXPLAIN QUERY PLAN UPDATE listens SET artist_blacklisted = ?
		WHERE user_id = ? AND primary_artist_id = ?
	`, true, 1, 2).Scan(&id, &parent, &unused, &detail))
	t.Log(detail)
	if !strings.Contains(detail, "listens_by_primary_artist (user_id=? AND primary_artist_id=?)") {
		t.Fatalf("blacklist update only needs rows for one user and artist, got plan %q", detail)
	}
}

func TestRecentRequestMigrationKeepsPreUpgradeAttemptsInRollingHour(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	schema, err := fs.Sub(migrations, "migrations")
	must(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, db.writer, schema)
	must(t, err)
	const bucket = 5 * time.Minute

	// The migration reads the clock, so retry if it crosses a bucket boundary.
	for attempt := 0; ; attempt++ {
		_, err = provider.DownTo(ctx, 16)
		must(t, err)
		before := time.Now().UTC()
		hour := before.Truncate(time.Hour)
		_, err = db.writer.ExecContext(ctx, `DELETE FROM spotify_usage`)
		must(t, err)
		for _, row := range []struct {
			at               time.Time
			dimension, label string
			count            int
		}{
			{hour.Add(-2 * time.Hour), "source", "polling", 7},
			{hour.Add(-time.Hour), "source", "import", 10},
			{hour.Add(-time.Hour), "source", "polling", 5},
			{hour.Add(-time.Hour), "outcome", "ok", 15},
			{hour, "source", "polling", 4},
			{hour, "source", "isrc", 2},
			{hour, "outcome", "ok", 6},
		} {
			_, err = db.writer.ExecContext(ctx, `INSERT INTO spotify_usage (hour_ms, dimension, label, count) VALUES (?, ?, ?, ?)`,
				row.at.UnixMilli(), row.dimension, row.label, row.count)
			must(t, err)
		}
		_, err = provider.Up(ctx)
		must(t, err)
		after := time.Now().UTC()
		if before.Truncate(bucket) != after.Truncate(bucket) && attempt < 3 {
			continue
		}

		// Each hourly total sits in the last bucket of its hour, or the bucket
		// of the upgrade, so it stays in the rolling hour as long as any of
		// its attempts could.
		rows, err := db.Read().ListSpotifyRecentRequests(ctx, 0)
		must(t, err)
		got := map[time.Time]int64{}
		for _, row := range rows {
			got[time.UnixMilli(row.BucketMS).UTC()] = row.Count
		}
		want := map[time.Time]int64{hour.Add(-bucket): 15, before.Truncate(bucket): 6}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("seeded buckets = %v, want %v", got, want)
		}

		// Later attempts add to the seeded counts once.
		must(t, db.Write(ctx, func(tx *Tx) error {
			return tx.RecordSpotifyRecentRequest(ctx, before.Truncate(bucket).UnixMilli())
		}))
		_, err = provider.Up(ctx)
		must(t, err)
		rows, err = db.Read().ListSpotifyRecentRequests(ctx, before.Truncate(bucket).UnixMilli())
		must(t, err)
		if len(rows) != 1 || rows[0].Count != 7 {
			t.Fatalf("buckets after an attempt and a repeated upgrade = %+v", rows)
		}
		return
	}
}
