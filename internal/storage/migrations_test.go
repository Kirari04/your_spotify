package storage

import (
	"database/sql"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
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

func TestLocalLoginMigrationKeepsAccountsAndSessions(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	schema, err := fs.Sub(migrations, "migrations")
	must(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, db.writer, schema)
	must(t, err)
	_, err = provider.DownTo(ctx, 19)
	must(t, err)
	expires := time.Now().Add(time.Hour).UnixMilli()
	_, err = db.writer.ExecContext(ctx, `
		INSERT INTO users (id, spotify_id, display_name, admin) VALUES (4, 'owner', 'Owner', TRUE);
		INSERT INTO sessions (token_hash, user_id, expires_at_ms) VALUES (zeroblob(32), 4, ?);
	`, expires)
	must(t, err)
	_, err = provider.Up(ctx)
	must(t, err)
	user, err := db.Read().GetSessionUser(ctx, storedb.GetSessionUserParams{TokenHash: make([]byte, 32), NowMS: time.Now().UnixMilli()})
	must(t, err)
	if user.ID != 4 || !user.Admin || user.DisplayName != "Owner" {
		t.Fatalf("session user after upgrade = %+v", user)
	}
	// Usernames are unique without regard to case and stored in lower case.
	must(t, db.Write(ctx, func(tx *Tx) error {
		return tx.PutLocalCredentials(ctx, storedb.PutLocalCredentialsParams{UserID: 4, Username: "owner", PasswordHash: "x"})
	}))
	_, err = db.writer.ExecContext(ctx, `INSERT INTO users (id, spotify_id, display_name) VALUES (5, 'member', 'Member')`)
	must(t, err)
	for _, username := range []string{"OWNER", "Owner"} {
		_, err = db.writer.ExecContext(ctx, `INSERT INTO local_credentials (user_id, username, password_hash, updated_at_ms) VALUES (5, ?, 'x', 0)`, username)
		if err == nil {
			t.Fatalf("stored the username %q twice", username)
		}
	}
	_, err = db.writer.ExecContext(ctx, `INSERT INTO local_credentials (user_id, username, password_hash, updated_at_ms) VALUES (5, 'owner', 'x', 0)`)
	if err == nil {
		t.Fatal("stored a duplicate username")
	}
	// Deleting an account removes its credentials and reset links.
	must(t, db.Write(ctx, func(tx *Tx) error {
		return tx.CreatePasswordResetToken(ctx, storedb.CreatePasswordResetTokenParams{TokenHash: make([]byte, 32), UserID: 4, ExpiresAtMS: expires})
	}))
	_, err = db.writer.ExecContext(ctx, `DELETE FROM users WHERE id = 4`)
	must(t, err)
	var remaining int
	must(t, db.writer.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM local_credentials) + (SELECT COUNT(*) FROM password_reset_tokens)`).Scan(&remaining))
	if remaining != 0 {
		t.Fatalf("%d credential rows outlived their account", remaining)
	}
	_, err = provider.DownTo(ctx, 19)
	must(t, err)
}

func TestOnboardingMigrationSkipsExistingAccounts(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	schema, err := fs.Sub(migrations, "migrations")
	must(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, db.writer, schema)
	must(t, err)
	_, err = provider.DownTo(ctx, 21)
	must(t, err)
	_, err = db.writer.ExecContext(ctx, `
		INSERT INTO users (id, spotify_id, display_name) VALUES
		  (1, 'imported', 'Imported'), (2, 'fresh', 'Fresh'), (3, 'hidden', 'Hidden'),
		  (4, 'partial', 'Partial'), (5, 'legacy', 'Legacy'), (6, 'empty', 'Empty');
		INSERT INTO tracks (id, spotify_id, name, duration_ms) VALUES (1, 'track', 'Track', 1000);
		INSERT INTO listens (id, user_id, track_id, original_track_id, played_at_ms, duration_ms, removed) VALUES
		  (1, 1, 1, 1, 1400000000000, 1000, FALSE),
		  (2, 1, 1, 1, 1300000000000, 1000, FALSE),
		  (3, 1, 1, 1, 1200000000000, 1000, TRUE),
		  (4, 2, 1, 1, 1500000000000, 1000, FALSE),
		  (5, 3, 1, 1, 1500000000000, 1000, TRUE),
		  (6, 4, 1, 1, 1500000000000, 1000, FALSE),
		  (7, 5, 1, 1, 1500000000000, 1000, FALSE),
		  (8, 6, 1, 1, 1500000000000, 1000, FALSE);
		INSERT INTO history_imported_listens (listen_id) VALUES (1), (2), (3), (5), (6);
		INSERT INTO import_jobs (user_id, kind, status, position, checkpoint, metadata_json, created_at_ms, updated_at_ms) VALUES
		  (1, 'privacy', 'success', 3, '{}', '{}', 1, 1),
		  (3, 'full-privacy', 'success', 1, '{}', '{}', 1, 1),
		  (4, 'privacy', 'failed', 1, '{}', '{}', 1, 1),
		  (4, 'privacy', 'removed', 1, '{}', '{}', 1, 1),
		  (4, 'privacy', 'paused', 1, '{}', '{}', 1, 1),
		  (5, 'privacy', 'success', 9, '{}', '{"files":0,"legacy_migration":{}}', 1, 1),
		  (6, 'privacy', 'success', 0, '{}', '{}', 1, 1);
	`)
	must(t, err)
	_, err = provider.Up(ctx)
	must(t, err)
	for id, want := range map[int64]storedb.AccountOnboarding{
		// Counts span every visible imported play and no import time is claimed.
		1: {UserID: 1, HistoryReadyState: "seen", HistoryReadyAdded: sql.NullInt64{Int64: 2, Valid: true},
			HistoryReadyOldestMS: sql.NullInt64{Int64: 1300000000000, Valid: true}},
		2: {UserID: 2, HistoryReadyState: "eligible"},
		3: {UserID: 3, HistoryReadyState: "eligible"},
		// Plays from unfinished or cleared imports alone keep the welcome.
		4: {UserID: 4, HistoryReadyState: "eligible"},
		// Legacy plays carry no import marker; the finished import is the evidence.
		5: {UserID: 5, HistoryReadyState: "seen"},
		// A finished import that added no visible plays leaves the welcome.
		6: {UserID: 6, HistoryReadyState: "eligible"},
	} {
		got, err := db.Read().GetAccountOnboarding(ctx, id)
		must(t, err)
		if got != want {
			t.Errorf("account %d onboarding = %+v, want %+v", id, got, want)
		}
	}
}

func TestSpotifyTrackingHistoryMigrationPreservesTheLastRecordedGaps(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	schema, err := fs.Sub(migrations, "migrations")
	must(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, db.writer, schema)
	must(t, err)
	_, err = provider.DownTo(ctx, 23)
	must(t, err)
	_, err = db.writer.ExecContext(ctx, `
		INSERT INTO users (id, spotify_id, display_name) VALUES
		  (1, 'resolved', 'Resolved'), (2, 'ongoing', 'Ongoing'), (3, 'no-check', 'No check');
		INSERT INTO spotify_tracking (user_id, last_checked_at_ms, interruption_count, interruption_started_at_ms, interruption_ended_at_ms)
		VALUES (1, 2000, 3, 1000, 2000), (2, 3000, 1, 3200, NULL), (3, NULL, 1, 4000, NULL);
	`)
	must(t, err)
	_, err = provider.Up(ctx)
	must(t, err)

	for _, row := range []struct {
		id, count, since, start int64
		checked, end            sql.NullInt64
	}{
		{1, 3, 1000, 1000, sql.NullInt64{Int64: 2000, Valid: true}, sql.NullInt64{Int64: 2000, Valid: true}},
		{2, 1, 3000, 3200, sql.NullInt64{Int64: 3000, Valid: true}, sql.NullInt64{}},
		{3, 1, 4000, 4000, sql.NullInt64{}, sql.NullInt64{}},
	} {
		status, err := db.Read().GetSpotifyTracking(ctx, row.id)
		must(t, err)
		gap, err := db.Read().LatestSpotifyTrackingInterruption(ctx, row.id)
		must(t, err)
		if status.RecordedSinceMS != row.since || status.InterruptionCount != row.count ||
			status.LastCheckedAtMS != row.checked || status.LastRejectedAtMS.Valid ||
			gap.Cause != "unknown" || gap.StartedAtMS != row.start || gap.EndedAtMS != row.end {
			t.Errorf("account %d migrated to tracking %+v, latest interruption %+v", row.id, status, gap)
		}
	}
}
