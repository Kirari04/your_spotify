package migrationdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/importdb"
	"github.com/Kirari04/your_spotify/internal/importservice"
	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type fixture struct {
	source mongomigrate.SourceInfo
	rows   map[mongomigrate.Collection][]bson.Raw
	stop   mongomigrate.Collection
}

var interrupted = errors.New("fixture interruption")

func (f *fixture) Inspect(context.Context) (mongomigrate.SourceInfo, error) {
	counts := make(map[mongomigrate.Collection]int64, len(f.rows))
	for collection, rows := range f.rows {
		counts[collection] = int64(len(rows))
	}
	data, err := json.Marshal(struct {
		mongomigrate.SourceInfo
		Counts map[mongomigrate.Collection]int64
	}{f.source, counts})
	if err != nil {
		return mongomigrate.SourceInfo{}, err
	}
	var snapshot mongomigrate.SourceInfo
	err = json.Unmarshal(data, &snapshot)
	return snapshot, err
}

func (f *fixture) Stream(_ context.Context, c mongomigrate.Collection, _ int32, visit func(bson.Raw) error) error {
	for i, row := range f.rows[c] {
		if err := visit(row); err != nil {
			return err
		}
		if i == 0 && c == f.stop {
			return interrupted
		}
	}
	return nil
}

func objectID(i int) bson.ObjectID {
	id, err := bson.ObjectIDFromHex(fmt.Sprintf("%024x", i))
	if err != nil {
		panic(err)
	}
	return id
}

func (f *fixture) add(t *testing.T, c mongomigrate.Collection, id int, fields bson.M) {
	t.Helper()
	fields["_id"] = objectID(id)
	row, err := bson.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	f.rows[c] = append(f.rows[c], row)
	f.source.CollectionUUIDs[c] = string(c) + "-fixture"
}

func sourceFixture(t *testing.T, edition mongomigrate.Edition) *fixture {
	t.Helper()
	f := &fixture{source: mongomigrate.SourceInfo{
		Database: "fixture", Edition: edition, CollectionUUIDs: map[mongomigrate.Collection]string{},
	}, rows: map[mongomigrate.Collection][]bson.Raw{}}
	date := time.Date(2025, 6, 8, 11, 12, 13, 8000000, time.UTC)
	user := bson.M{
		"username": "Listener", "admin": true, "spotifyId": "user-spotify",
		"spotifyReauthRequired": true, "accessToken": "synthetic-access", "refreshToken": "synthetic-refresh",
		"publicToken": "synthetic-share", "expiresIn": date.Add(time.Hour).UnixMilli(), "spotifyAuthDate": date,
		"firstListenedAt": date, "lastImport": "retained-marker",
		"settings": bson.M{"darkMode": "light", "timezone": "Europe/Helsinki", "nbElements": 7,
			"weekStartsOn": 0, "blacklistedArtists": bson.A{"artist", "missing-blacklist"}},
	}
	if edition == mongomigrate.Upstream120 {
		f.source.LastMigration = "1708973485302-add_language_to_user.js"
		user["lastTimestamp"] = date.UnixMilli()
		user["tracks"] = bson.A{objectID(21)}
	} else {
		f.source.LastMigration = "1795287113610-normalize_isrcs.js"
	}
	f.add(t, mongomigrate.Users, 1, user)
	f.add(t, mongomigrate.Users, 2, bson.M{"username": "No plays", "spotifyId": "no-plays"})
	f.add(t, mongomigrate.Artists, 10, bson.M{"id": "artist", "name": "Artist", "mbGenres": bson.A{"jazz"}})
	f.add(t, mongomigrate.Albums, 11, bson.M{"id": "album", "name": "Album", "artists": bson.A{"artist"},
		"images": bson.A{bson.M{"url": "https://example.test/cover", "height": 640, "width": 640}}})
	for i, name := range []string{"alias", "intermediate", "canonical"} {
		track := bson.M{"id": name, "name": name, "duration_ms": 180000, "album": "album", "artists": bson.A{"artist"},
			"isrc": "us-xyz-00-00001"}
		if edition == mongomigrate.Hanuta && i < 2 {
			track["mergedInto"] = []string{"intermediate", "canonical"}[i]
		}
		f.add(t, mongomigrate.Tracks, 12+i, track)
	}
	play := func(track string) bson.M {
		return bson.M{"owner": objectID(1), "id": track, "albumId": "album", "played_at": date,
			"durationMs": 152113, "primaryArtistId": "artist", "artistIds": bson.A{"artist", "missing-credit", "artist"}}
	}
	f.add(t, mongomigrate.Listens, 21, play("alias"))
	f.add(t, mongomigrate.Listens, 22, play("alias"))
	hidden := play("canonical")
	hidden["blacklistedBy"] = bson.A{"unknown", "unknown"}
	f.add(t, mongomigrate.Listens, 23, hidden)
	removed := play("alias")
	removed["blacklistedBy"] = bson.A{"artist", "listen"}
	f.add(t, mongomigrate.Listens, 24, removed)
	orphan := play("missing-track")
	orphan["owner"] = objectID(99)
	orphan["played_at"] = bson.DateTime(253402300800000)
	f.add(t, mongomigrate.Listens, 25, orphan)
	importRow := bson.M{"user": objectID(1), "type": "privacy", "status": "progress",
		"current": 3, "total": 5, "metadata": bson.A{"/tmp/imports/second.json", "/tmp/imports/first.json"},
		"createdAt": date, "updatedAt": date}
	if edition == mongomigrate.Hanuta {
		importRow["status"] = "waiting"
		importRow["slowdownMs"] = 1340
		importRow["rateLimitedUntil"] = date.Add(time.Hour)
		importRow["budgetWait"] = true
		importRow["lookups"] = bson.M{"done": 2, "total": 7}
		f.add(t, mongomigrate.AlbumTracklists, 30, bson.M{"albumId": "album", "fetchedAt": date,
			"entries": bson.A{bson.M{"id": "canonical", "isrc": nil}, bson.M{"id": "alias"}}})
		f.add(t, mongomigrate.ISRCLookups, 31, bson.M{"trackId": "alias", "isrc": nil, "fetchedAt": date})
		f.add(t, mongomigrate.ISRCMergeJobs, 32, bson.M{"startedBy": objectID(1), "slowdownMs": 2133,
			"applying": true, "budgetWait": true, "lastApply": bson.M{"at": date, "tracksMerged": 3}})
		f.add(t, mongomigrate.SpotifyUsages, 33, bson.M{"hour": date.Truncate(time.Hour),
			"sources": bson.M{"import": 20, "polling": 41}, "outcomes": bson.M{"ok": 61}})
		f.add(t, mongomigrate.SpotifyLimitEvents, 34, bson.M{"at": date, "lastAt": date, "kind": "quota",
			"source": "import", "count": 2, "gaveUp": 1, "requests24h": bson.M{"import": 20}})
	}
	prefs := bson.M{"allowRegistrations": false, "allowAffinity": true, "spotifyDailyBudget": 5312}
	if edition == mongomigrate.Hanuta {
		prefs["spotifyBlock"] = bson.M{"kind": "quota", "until": date.Add(time.Hour)}
	}
	f.add(t, mongomigrate.GlobalPreferences, 35, prefs)
	f.add(t, mongomigrate.Imports, 36, importRow)
	f.add(t, mongomigrate.Imports, 37, bson.M{"user": objectID(1), "type": "full-privacy", "status": "waiting", "current": 0, "total": 2,
		"metadata": bson.A{"/tmp/imports/../outside", "/tmp/imports/escape", "/tmp/imports/absent"}})
	f.add(t, mongomigrate.Imports, 38, bson.M{"user": objectID(2), "type": "privacy", "status": "success", "current": 1, "total": 1,
		"createdAt": date, "updatedAt": date})
	return f
}

func openSink(t *testing.T, path string, opts Options) (*storage.Store, *Sink) {
	t.Helper()
	db, err := storage.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	sink, err := New(db, opts)
	if err != nil {
		t.Fatal(err)
	}
	return db, sink
}

func TestMigrateSQLiteAndResume(t *testing.T) {
	for _, edition := range []mongomigrate.Edition{mongomigrate.Upstream120, mongomigrate.Hanuta} {
		t.Run(string(edition), func(t *testing.T) {
			ctx := t.Context()
			root := t.TempDir()
			path := filepath.Join(root, "migration.sqlite")
			opts := Options{}
			if edition == mongomigrate.Hanuta {
				opts.UploadSourceRoot, opts.UploadDestinationRoot = filepath.Join(root, "legacy"), filepath.Join(root, "uploads")
				if err := os.Mkdir(opts.UploadSourceRoot, 0o700); err != nil {
					t.Fatal(err)
				}
				for i, name := range []string{"first.json", "second.json"} {
					if err := os.WriteFile(filepath.Join(opts.UploadSourceRoot, name), []byte("["+strconv.Itoa(i)+"]"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				outside := filepath.Join(root, "outside")
				if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(opts.UploadSourceRoot, "escape")); err != nil {
					t.Fatal(err)
				}
			}

			f := sourceFixture(t, edition)
			db, sink := openSink(t, path, opts)
			f.stop = mongomigrate.Listens
			if _, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{BatchRows: 1}); !errors.Is(err, interrupted) {
				t.Fatalf("interrupted run returned %v", err)
			}
			first := lookupMapping(t, db, mongomigrate.Listens, 21)
			if err := CheckReady(ctx, db); !errors.Is(err, ErrIncomplete) {
				t.Fatalf("readiness during migration: %v", err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}

			db, sink = openSink(t, path, opts)
			different := f.source
			different.Database = "other"
			if err := sink.Begin(ctx, different, mongomigrate.ContractVersion); err == nil {
				t.Fatal("resumed against a different source")
			}
			f.stop = ""
			report, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{BatchRows: 3})
			if err != nil || !report.Validated || report.Expected.Counts[mongomigrate.Listens] != 5 {
				t.Fatalf("migration result %+v, error %v", report, err)
			}
			if first.DestinationID != lookupMapping(t, db, mongomigrate.Listens, 21).DestinationID {
				t.Fatal("replay changed the first listen's SQLite identity")
			}
			if err := CheckReady(ctx, db); err != nil {
				t.Fatal(err)
			}
			if _, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{}); !errors.Is(err, ErrComplete) {
				t.Fatalf("completed rerun returned %v", err)
			}
			different, err = f.Inspect(ctx)
			if err != nil {
				t.Fatal(err)
			}
			different.Database = "other"
			if err := sink.Begin(ctx, different, mongomigrate.ContractVersion); err == nil || errors.Is(err, ErrComplete) {
				t.Fatalf("completed rerun from another source returned %v", err)
			}
			checkMigratedFixture(t, db, sink, opts, edition)
		})
	}
}

func TestMigrationReviewableAccounts(t *testing.T) {
	ctx := t.Context()
	f := sourceFixture(t, mongomigrate.Hanuta)
	f.add(t, mongomigrate.Users, 3, bson.M{
		"username": "Unsupported settings", "spotifyId": "review-user",
		"settings": bson.M{"darkMode": "auto", "nbElements": 0, "weekStartsOn": 8, "metricUsed": "duration"},
	})
	f.add(t, mongomigrate.Users, 4, bson.M{
		"username": "Unusable account", "accessToken": "discard-access",
		"refreshToken": "discard-refresh", "publicToken": "discard-share",
	})
	db, sink := openSink(t, filepath.Join(t.TempDir(), "migration.sqlite"), Options{})
	report, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{})
	if err != nil || !report.Validated || report.Issues[mongomigrate.InvalidAccountSettings].Count != 1 {
		t.Fatalf("migration result %+v, error %v", report, err)
	}
	projected := lookupMapping(t, db, mongomigrate.Users, 3)
	settings, err := db.Read().GetUserSettings(ctx, projected.DestinationID.Int64)
	if err != nil || settings.DarkMode != "follow" || settings.NbElements != 10 ||
		settings.WeekStartsOn != 1 || settings.MetricUsed != "duration" {
		t.Fatalf("projected settings %+v, error %v", settings, err)
	}
	details, err := decodeDetails[accountDetails](projected)
	if err != nil || details.OriginalSettings == nil || details.OriginalSettings.DarkMode != "auto" ||
		details.OriginalSettings.NBElements != 0 || details.OriginalSettings.WeekStartsOn != 8 {
		t.Fatalf("original settings %+v, error %v", details.OriginalSettings, err)
	}
	unprojected := lookupMapping(t, db, mongomigrate.Users, 4)
	if unprojected.DestinationID.Valid || strings.Contains(unprojected.DetailsJSON, "discard-") {
		t.Fatal("unusable account or its credentials were stored")
	}
}

func lookupMapping(t *testing.T, db *storage.Store, c mongomigrate.Collection, id int) storedb.MongoSourceRecord {
	t.Helper()
	row, err := db.Read().GetMongoSourceRecord(t.Context(), storedb.GetMongoSourceRecordParams{Collection: string(c), SourceID: objectID(id).Hex()})
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func checkMigratedFixture(t *testing.T, db *storage.Store, sink *Sink, opts Options, edition mongomigrate.Edition) {
	t.Helper()
	ctx := t.Context()
	q := db.Read()
	user, err := q.GetUserByShareToken(ctx, nonempty("synthetic-share"))
	if err != nil || !user.Admin || !user.SpotifyReauthRequired || user.LastImport.String != "retained-marker" {
		t.Fatalf("migrated account differs, err %v", err)
	}
	// Only a finished legacy import counts as history the account already saw arrive.
	if _, err := q.GetAccountOnboarding(ctx, user.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("account with an unfinished legacy import has onboarding state, err %v", err)
	}
	finished, err := q.GetAccountOnboarding(ctx, lookupMapping(t, db, mongomigrate.Users, 2).DestinationID.Int64)
	if err != nil || finished.HistoryReadyState != "seen" || finished.GettingStartedPending || finished.HistoryReadyAdded.Valid {
		t.Fatalf("account with a finished legacy import = %+v, %v", finished, err)
	}
	settings, err := q.GetUserSettings(ctx, user.ID)
	if err != nil || settings.DarkMode != "light" || settings.NbElements != 7 || settings.Timezone.String != "Europe/Helsinki" || settings.WeekStartsOn != 0 {
		t.Fatalf("migrated settings = %+v, %v", settings, err)
	}
	creds, err := q.GetSpotifyCredentials(ctx, user.ID)
	if err != nil || creds.AccessToken.String != "synthetic-access" || creds.RefreshToken.String != "synthetic-refresh" ||
		creds.ExpiresAtMS.Int64-creds.AuthorizedAtMS.Int64 != time.Hour.Milliseconds() {
		t.Fatal("migrated credentials differ")
	}
	page, err := db.ListHistory(ctx, storage.HistoryQuery{UserID: user.ID})
	wantTrack := "alias"
	if edition == mongomigrate.Hanuta {
		wantTrack = "canonical"
	}
	if err != nil || len(page.Listens) != 2 || page.Listens[0].ID == page.Listens[1].ID ||
		page.Listens[0].PlayedAt != page.Listens[1].PlayedAt || page.Listens[0].TrackSpotifyID != wantTrack ||
		page.Listens[0].DurationMS != 152113 || len(page.Listens[0].Artists) != 2 {
		t.Fatalf("visible history differs: %+v, %v", page, err)
	}
	removed, err := db.ListHistory(ctx, storage.HistoryQuery{UserID: user.ID, RemovedOnly: true})
	if err != nil || len(removed.Listens) != 1 {
		t.Fatalf("removed plays: %+v, %v", removed, err)
	}
	dbPlay, err := readListen(ctx, q, lookupMapping(t, db, mongomigrate.Listens, 23))
	if err != nil || !dbPlay.OverallHidden || !reflect.DeepEqual(dbPlay.VisibilityReasons, []string{"unknown", "unknown"}) {
		t.Fatalf("legacy visibility: %+v, %v", dbPlay, err)
	}
	issues := make(map[mongomigrate.IssueCode]int)
	err = sink.VisitIssues(ctx, func(code mongomigrate.IssueCode, _ mongomigrate.Issue) error {
		issues[code]++
		return nil
	})
	if err != nil || issues["unprojected-listen"] != 1 || issues["unresolved-user-blacklisted-artist"] != 1 ||
		issues["import-unable-to-resume"] < 1 {
		t.Fatalf("review issues: %v, %v", issues, err)
	}
	mapping := lookupMapping(t, db, mongomigrate.Imports, 36)
	job, err := q.GetImportJob(ctx, mapping.DestinationID.Int64)
	if err != nil || job.Position != 0 || job.Checkpoint != "{}" || job.Total.Int64 != 5 {
		t.Fatalf("new import checkpoint: %+v, %v", job, err)
	}
	var runtime runtimeImportDetails
	if err := json.Unmarshal([]byte(job.MetadataJSON), &runtime); err != nil || runtime.Migration.Legacy.Current != 3 {
		t.Fatalf("legacy import checkpoint: %+v, %v", runtime, err)
	}
	details := runtime.Migration
	if edition == mongomigrate.Upstream120 {
		if details.Resumable || job.UploadPath.Valid || job.Status != "paused" {
			t.Fatal("an import without a source root was made runnable")
		}
		return
	}

	if !details.Resumable || !job.RetryAtMS.Valid || job.Status != "waiting" || !details.Legacy.BudgetWait ||
		details.Legacy.SlowdownMS == nil || *details.Legacy.SlowdownMS != 1340 {
		t.Fatalf("expected preserved wait and resumable uploads: %+v, %+v", job, details)
	}
	paths, err := RetainedUploadPaths(job)
	if err != nil || len(paths) != 2 {
		t.Fatalf("retained paths: %v, %v", paths, err)
	}
	for i, want := range []string{"[1]", "[0]"} {
		got, err := os.ReadFile(filepath.Join(opts.UploadDestinationRoot, paths[i]))
		if err != nil || string(got) != want {
			t.Fatalf("copied file %d: %s (%v)", i, got, err)
		}
	}
	unsafe, err := decodeDetails[importDetails](lookupMapping(t, db, mongomigrate.Imports, 37))
	if err != nil || unsafe.Resumable || unsafe.Files[0].Problem != "invalid-upload-path" || unsafe.Files[1].Problem != "nonregular-upload-file" ||
		unsafe.Files[2].Problem != "missing-upload-file" {
		t.Fatalf("unsafe uploads: %+v, %v", unsafe, err)
	}
	state, err := decodeDetails[mergeJobDetails](lookupMapping(t, db, mongomigrate.ISRCMergeJobs, 32))
	if err != nil || !state.Job.Applying || !state.Job.BudgetWait || state.Job.LastApply.TracksMerged != 3 || state.StartedByUserID != key(user.ID) {
		t.Fatalf("merge state: %+v, %v", state, err)
	}
	block, err := q.GetSpotifyBlock(ctx)
	if err != nil || block.Kind != "quota" {
		t.Fatalf("Spotify block: %+v, %v", block, err)
	}
}

func TestWriteBatchRollsBackAndRefusesPopulatedDatabase(t *testing.T) {
	ctx := t.Context()
	f := sourceFixture(t, mongomigrate.Upstream120)
	db, sink := openSink(t, filepath.Join(t.TempDir(), "migration.sqlite"), Options{})
	if err := sink.Begin(ctx, f.source, mongomigrate.ContractVersion); err != nil {
		t.Fatal(err)
	}
	first, _, err := mongomigrate.Decode(mongomigrate.Users, f.rows[mongomigrate.Users][0])
	if err != nil {
		t.Fatal(err)
	}
	duplicate := *first.(*mongomigrate.Account)
	duplicate.SourceID = mongomigrate.SourceID(objectID(90).Hex())
	batch := mongomigrate.Batch{Collection: mongomigrate.Users, Records: []mongomigrate.Record{first, &duplicate}}
	if err := sink.WriteBatch(ctx, batch); err == nil {
		t.Fatal("duplicate account should reject the batch")
	}
	count, err := db.Read().CountUsers(ctx)
	if err != nil || count != 0 {
		t.Fatalf("rolled back transaction left %d accounts: %v", count, err)
	}
	if _, err := db.Read().GetMongoSourceRecord(ctx, storedb.GetMongoSourceRecordParams{
		Collection: string(mongomigrate.Users), SourceID: string(first.MongoID()),
	}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rolled back transaction left a mapping: %v", err)
	}

	db, sink = openSink(t, filepath.Join(t.TempDir(), "existing.sqlite"), Options{})
	if err := db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "existing", DisplayName: "Existing"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := sink.Begin(ctx, f.source, mongomigrate.ContractVersion); err == nil {
		t.Fatal("migration adopted a populated destination")
	}
	if err := CheckReady(ctx, db); err != nil {
		t.Fatal(err)
	}
}

type beforeReadback struct {
	*Sink
	change func() error
}

func (s beforeReadback) Readback(ctx context.Context) (mongomigrate.Validation, error) {
	if err := s.change(); err != nil {
		return mongomigrate.Validation{}, err
	}
	return s.Sink.Readback(ctx)
}

func TestValidationUsesPersistedPlayback(t *testing.T) {
	ctx := t.Context()
	f := sourceFixture(t, mongomigrate.Hanuta)
	path := filepath.Join(t.TempDir(), "migration.sqlite")
	db, sink := openSink(t, path, Options{})
	wrapped := beforeReadback{Sink: sink, change: func() error {
		conn, err := sql.Open("sqlite", path)
		if err != nil {
			return err
		}
		defer conn.Close()
		_, err = conn.ExecContext(ctx, "UPDATE listens SET duration_ms = duration_ms + 1 WHERE id = 1")
		return err
	}}
	if report, err := mongomigrate.Run(ctx, f, wrapped, mongomigrate.Options{}); err == nil || report.Validated {
		t.Fatalf("validation passed after playback changed: %+v, %v", report, err)
	}
	if err := CheckReady(ctx, db); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("readiness after failed validation: %v", err)
	}
	if report, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{}); err != nil || !report.Validated {
		t.Fatalf("replay did not repair changed playback: %+v, %v", report, err)
	}
}

func TestValidationChecksRetainedUploadBytes(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	opts := Options{UploadSourceRoot: filepath.Join(root, "legacy"), UploadDestinationRoot: filepath.Join(root, "uploads")}
	if err := os.Mkdir(opts.UploadSourceRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first.json", "second.json"} {
		if err := os.WriteFile(filepath.Join(opts.UploadSourceRoot, name), []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f := sourceFixture(t, mongomigrate.Hanuta)
	db, sink := openSink(t, filepath.Join(root, "migration.sqlite"), opts)
	wrapped := beforeReadback{Sink: sink, change: func() error {
		details, err := decodeDetails[importDetails](lookupMapping(t, db, mongomigrate.Imports, 36))
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(opts.UploadDestinationRoot, details.Files[0].Path), []byte("[1]"), 0o600)
	}}
	if report, err := mongomigrate.Run(ctx, f, wrapped, mongomigrate.Options{}); err == nil || report.Validated {
		t.Fatalf("validation passed after upload changed: %+v, %v", report, err)
	}
	if report, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{}); err != nil || !report.Validated {
		t.Fatalf("replay did not repair changed upload: %+v, %v", report, err)
	}
}

type rejectSpotify struct{}

func (rejectSpotify) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("fixture should run without accessing Spotify")
}

func TestRetainedImportResumesFromRestoredBackup(t *testing.T) {
	for _, edition := range []mongomigrate.Edition{mongomigrate.Upstream120, mongomigrate.Hanuta} {
		t.Run(string(edition), func(t *testing.T) {
			ctx := t.Context()
			root := t.TempDir()
			opts := Options{UploadSourceRoot: filepath.Join(root, "legacy"), UploadDestinationRoot: filepath.Join(root, "imports")}
			if err := os.Mkdir(opts.UploadSourceRoot, 0o700); err != nil {
				t.Fatal(err)
			}
			data := `[{"endTime":"2025-01-02 12:45","artistName":"Fixture","trackName":"Short play","msPlayed":1000}]`
			for _, name := range []string{"first.json", "second.json"} {
				if err := os.WriteFile(filepath.Join(opts.UploadSourceRoot, name), []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			f := &fixture{source: mongomigrate.SourceInfo{
				Database: "fixture", Edition: edition, CollectionUUIDs: map[mongomigrate.Collection]string{},
			}, rows: map[mongomigrate.Collection][]bson.Raw{}}
			f.add(t, mongomigrate.Users, 1, bson.M{
				"username": "Fixture", "spotifyId": "fixture",
				"accessToken": "synthetic-token", "expiresIn": time.Now().Add(time.Hour).UnixMilli(),
			})
			state := bson.M{
				"user": objectID(1), "type": "privacy", "status": "progress", "current": 1, "total": 2,
				"metadata": bson.A{"/tmp/imports/second.json", "/tmp/imports/first.json"},
			}
			if edition == mongomigrate.Hanuta {
				state["status"] = "waiting"
				state["rateLimitedUntil"] = time.Now().Add(-time.Minute)
			}
			f.add(t, mongomigrate.Imports, 2, state)
			db, sink := openSink(t, filepath.Join(root, "migration.sqlite"), opts)
			if report, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{}); err != nil || !report.Validated {
				t.Fatalf("migration: %v, validated %t", err, report.Validated)
			}
			job, err := db.Read().GetImportJob(ctx, lookupMapping(t, db, mongomigrate.Imports, 2).DestinationID.Int64)
			if err != nil || !historyimport.ManagedUploadName(job.UploadPath.String) || job.Position != 0 {
				t.Fatalf("invalid worker handoff: %+v (%v)", job, err)
			}
			restore := t.TempDir()
			backup := filepath.Join(restore, "restored.sqlite")
			if err := db.Backup(ctx, backup); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.CopyFS(filepath.Join(restore, "imports"), os.DirFS(opts.UploadDestinationRoot)); err != nil {
				t.Fatal(err)
			}
			db, _ = openSink(t, backup, Options{})
			if err := CheckReady(ctx, db); err != nil {
				t.Fatal(err)
			}
			importStore := importdb.New(db)
			spotifyStore := spotifydb.New(db)
			queue, err := spotify.NewQueue(ctx, spotifyStore, rejectSpotify{}, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			client := spotify.NewClient(queue, spotifyStore, spotify.OAuthConfig{})
			service, err := importservice.New(db, importStore, func(context.Context, historyimport.Job, string) (spotify.Track, []spotify.Artist, error) {
				return spotify.Track{}, nil, errors.New("fixture unexpectedly needs catalog lookups")
			}, client, restore, nil)
			if err != nil {
				t.Fatal(err)
			}
			worker, cancel := context.WithTimeout(ctx, 3*time.Second)
			done := make(chan error, 1)
			go func() { done <- service.Run(worker) }()
			defer func() {
				cancel()
				if err := <-done; err != nil {
					t.Error(err)
				}
			}()
			tick := time.NewTicker(5 * time.Millisecond)
			defer tick.Stop()
			for {
				result, err := service.GetJob(worker, job.UserID, job.ID)
				if err != nil {
					t.Fatal(err)
				}
				if result.Status == importservice.StatusDone {
					if result.Position != 2 || importStore.ProcessedRows() != 2 {
						t.Fatalf("migration replay did not process both uploaded rows: %+v", result)
					}
					return
				}
				select {
				case <-worker.Done():
					t.Fatalf("migrated import did not finish: %+v", result)
				case <-tick.C:
				}
			}
		})
	}
}

// A fresh cutover applies migration 00017 to an empty database before the
// usage history arrives, so the migration itself must fill the rolling hour.
func TestMigratedUsageCountsTowardTheRollingHour(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "migration.sqlite")
	previous := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	current := previous.Add(time.Hour)
	f := sourceFixture(t, mongomigrate.Hanuta)
	f.rows[mongomigrate.SpotifyUsages] = nil
	f.add(t, mongomigrate.SpotifyUsages, 40, bson.M{"hour": previous,
		"sources": bson.M{"import": 200, "polling": 41}, "outcomes": bson.M{"ok": 241}})
	f.add(t, mongomigrate.SpotifyUsages, 41, bson.M{"hour": current,
		"sources": bson.M{"import": 50, "player": 10}, "outcomes": bson.M{"ok": 60}})
	f.add(t, mongomigrate.SpotifyUsages, 42, bson.M{"hour": previous.Add(-3 * time.Hour),
		"sources": bson.M{}, "outcomes": bson.M{}})

	// The first run stops after the first usage row and the second replays it.
	db, sink := openSink(t, path, Options{})
	f.stop = mongomigrate.SpotifyUsages
	if _, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{BatchRows: 1}); !errors.Is(err, interrupted) {
		t.Fatalf("interrupted run returned %v", err)
	}
	if count, err := recentRequests(ctx, db, previous.Add(55*time.Minute)); err != nil || count != 241 {
		t.Fatalf("first run stored %d recent requests, error %v", count, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, sink = openSink(t, path, Options{})
	f.stop = ""
	if report, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{BatchRows: 2}); err != nil || !report.Validated {
		t.Fatalf("migration result %+v, error %v", report, err)
	}

	budget := func(now time.Time) spotify.BudgetUsage {
		t.Helper()
		records, err := spotifydb.ReadBudgetRecords(ctx, db.Read(), now)
		if err != nil {
			t.Fatal(err)
		}
		return spotify.CalculateBudget(records, now)
	}
	for _, test := range []struct {
		at                time.Time
		hourlyUsed, daily int
		exhausted         spotify.BudgetWindow
	}{
		// Both hours count right after the cutover. The replayed row was not added twice.
		{at: current.Add(20 * time.Minute), hourlyUsed: 301, daily: 301, exhausted: spotify.BudgetHourly},
		// The previous hour leaves the rolling hour once a full hour has passed since its end.
		{at: current.Add(time.Hour + 2*time.Minute), hourlyUsed: 60, daily: 301},
		// Attempts from the current hour count for at most two hours from its start.
		{at: current.Add(time.Hour + 59*time.Minute), hourlyUsed: 60, daily: 301},
		{at: current.Add(2 * time.Hour), hourlyUsed: 0, daily: 301},
	} {
		usage := budget(test.at)
		if usage.HourlyUsed != test.hourlyUsed || usage.Used != test.daily || usage.Exhausted != test.exhausted ||
			usage.Budget != 5312 || usage.HourlyBudget != spotify.DefaultHourlyBudget {
			t.Errorf("at %v: %+v", test.at.Format(time.TimeOnly), usage)
		}
	}
}

func recentRequests(ctx context.Context, db *storage.Store, bucket time.Time) (int64, error) {
	return db.Read().SumMongoRecentRequests(ctx, storedb.SumMongoRecentRequestsParams{
		StartMS: bucket.UnixMilli(), EndMS: bucket.Add(spotify.RecentBucketSize).UnixMilli(),
	})
}

// seedRecentRequests runs the backfill of schema migration 00017 as of now.
// A database at version 16 has no rolling-hour buckets, so the table is
// emptied first to stand for one that a paused migration wrote before the
// upgrade.
func seedRecentRequests(t *testing.T, path string, now time.Time) {
	t.Helper()
	data, err := os.ReadFile("../storage/migrations/00017_spotify_hourly_budget.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	start := strings.Index(text, "INSERT INTO spotify_recent_requests")
	end := strings.Index(text, "-- +goose Down")
	if start < 0 || end < start || !strings.Contains(text[start:end], "unixepoch('now')") {
		t.Fatal("migration 00017 no longer has the expected backfill")
	}
	backfill := strings.ReplaceAll(text[start:end], "unixepoch('now')", strconv.FormatInt(now.Unix(), 10))
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), "DELETE FROM spotify_recent_requests;\n"+backfill); err != nil {
		t.Fatal(err)
	}
}

// A migration paused at schema version 16 has usage for the current hour but
// no rolling-hour buckets. Upgrading runs 00017, which places that hour's
// total at the upgrade bucket. Every resume replays all batches, so it must
// replace that total instead of adding the hour's total again at the end of
// the hour, however often it resumes.
func TestResumedMigrationAfterUpgradeCountsTheHourOnce(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "migration.sqlite")
	current := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	previous := current.Add(-time.Hour)
	upgrade := current.Add(20*time.Minute + 40*time.Second)
	f := sourceFixture(t, mongomigrate.Hanuta)
	f.rows[mongomigrate.SpotifyUsages] = nil
	f.add(t, mongomigrate.SpotifyUsages, 40, bson.M{"hour": current,
		"sources": bson.M{"import": 150, "player": 10}, "outcomes": bson.M{"ok": 160}})
	f.add(t, mongomigrate.SpotifyUsages, 41, bson.M{"hour": previous,
		"sources": bson.M{"import": 200, "polling": 41}, "outcomes": bson.M{"ok": 241}})

	db, sink := openSink(t, path, Options{})
	f.stop = mongomigrate.SpotifyUsages
	if _, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{BatchRows: 1}); !errors.Is(err, interrupted) {
		t.Fatalf("interrupted run returned %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	seedRecentRequests(t, path, upgrade)
	db, sink = openSink(t, path, Options{})
	if count, err := recentRequests(ctx, db, current.Add(20*time.Minute)); err != nil || count != 160 {
		t.Fatalf("00017 placed %d requests at the upgrade bucket, error %v", count, err)
	}

	budget := func(now time.Time) spotify.BudgetUsage {
		t.Helper()
		records, err := spotifydb.ReadBudgetRecords(ctx, db.Read(), now)
		if err != nil {
			t.Fatal(err)
		}
		return spotify.CalculateBudget(records, now)
	}
	// The first resume stops again after replaying the current hour.
	if _, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{BatchRows: 1}); !errors.Is(err, interrupted) {
		t.Fatalf("second interrupted run returned %v", err)
	}
	if usage := budget(upgrade); usage.HourlyUsed != 160 {
		t.Fatalf("after the first resume the rolling hour holds %d requests, want 160", usage.HourlyUsed)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, sink = openSink(t, path, Options{})
	f.stop = ""
	if report, err := mongomigrate.Run(ctx, f, sink, mongomigrate.Options{BatchRows: 1}); err != nil || !report.Validated {
		t.Fatalf("migration result %+v, error %v", report, err)
	}
	for _, bucket := range []struct {
		at    time.Time
		count int64
	}{{current.Add(20 * time.Minute), 0}, {current.Add(55 * time.Minute), 160}, {previous.Add(55 * time.Minute), 241}} {
		if count, err := recentRequests(ctx, db, bucket.at); err != nil || count != bucket.count {
			t.Errorf("bucket %v holds %d requests, want %d, error %v", bucket.at.Format(time.TimeOnly), count, bucket.count, err)
		}
	}
	for _, test := range []struct {
		at                time.Time
		hourlyUsed, daily int
		exhausted         spotify.BudgetWindow
	}{
		{at: upgrade, hourlyUsed: 401, daily: 401, exhausted: spotify.BudgetHourly},
		{at: current.Add(time.Hour + 2*time.Minute), hourlyUsed: 160, daily: 401},
		{at: current.Add(time.Hour + 59*time.Minute), hourlyUsed: 160, daily: 401},
		{at: current.Add(2 * time.Hour), hourlyUsed: 0, daily: 401},
	} {
		usage := budget(test.at)
		if usage.HourlyUsed != test.hourlyUsed || usage.Used != test.daily || usage.Exhausted != test.exhausted {
			t.Errorf("at %v: %+v", test.at.Format(time.TimeOnly), usage)
		}
	}
}
