package importdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func openStore(t *testing.T, path string) *storage.Store {
	t.Helper()
	db, err := storage.Open(t.Context(), path)
	check(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func createUser(t *testing.T, db *storage.Store, name string) int64 {
	t.Helper()
	var user storedb.User
	check(t, db.Write(t.Context(), func(tx *storage.Tx) (err error) {
		user, err = tx.CreateUser(t.Context(), storedb.CreateUserParams{SpotifyID: name, DisplayName: name})
		return err
	}))
	return user.ID
}

func createJob(t *testing.T, db *storage.Store, ownerID int64, owner, kind string) historyimport.Job {
	t.Helper()
	var row storedb.ImportJob
	check(t, db.Write(t.Context(), func(tx *storage.Tx) (err error) {
		row, err = tx.CreateImportJob(t.Context(), storedb.CreateImportJobParams{
			UserID: ownerID, Kind: kind, Status: "progress", UploadPath: nullableText("synthetic.json"),
			MetadataJSON: `{"scheduler":"kept"}`, RetryAtMS: nullableID(42),
		})
		return err
	}))
	return Job(row, owner)
}

type testResolver struct {
	store    *Store
	resolved int
	prepared int
}

func (r *testResolver) Resolve(ctx context.Context, job historyimport.Job, key historyimport.Lookup) (*historyimport.Track, error) {
	r.resolved++
	if key.Title == "Missing" {
		return nil, nil
	}
	track := &historyimport.Track{
		ID: "release", Name: key.Title, AlbumID: "edition", ISRC: "us-x-123", ArtistIDs: []string{"lead", "guest"},
		DurationMS: 123000,
	}
	return track, nil
}

func (r *testResolver) Prepare(ctx context.Context, job historyimport.Job, track historyimport.Track) error {
	r.prepared++
	lead, guest := spotify.ArtistCredit{ID: "lead", Name: "Lead"}, spotify.ArtistCredit{ID: "guest", Name: "Guest"}
	return r.store.StageCatalog(ctx, job, spotify.Track{
		ID: track.ID, Name: track.Name, ISRC: track.ISRC, DurationMS: int(track.DurationMS),
		Artists: []spotify.ArtistCredit{lead, guest}, Album: spotify.Album{
			ID: "edition", Name: "Edition", Images: []spotify.Image{{URL: "https://example.test/cover"}},
			Artists: []spotify.ArtistCredit{lead},
		},
	}, []spotify.Artist{{ArtistCredit: lead, Genres: []string{"electronic"}}})
}

func TestPrivacyRestartAfterAtomicWriteFailure(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "history.sqlite")
	db := openStore(t, path)
	owner := createUser(t, db, "owner")
	job := createJob(t, db, owner, "owner", string(historyimport.Privacy))
	store := New(db)
	resolver := &testResolver{store: store}
	engine := historyimport.Engine{Sink: store, Cache: store, Planner: store, Resolver: resolver}
	check(t, spotifydb.New(db).WithIngestion(ctx, func(tx spotify.IngestionTx) error {
		if err := tx.UpsertArtist(ctx, spotify.Artist{
			ArtistCredit: spotify.ArtistCredit{ID: "lead", Name: "Lead"},
			Genres:       []string{"ambient"},
		}); err != nil {
			return err
		}
		_, err := tx.UpsertTrack(ctx, spotify.Track{
			ID: "canonical", Name: "Canonical", ISRC: "USX123", DurationMS: 130000,
			Album: spotify.Album{ID: "canonical-album", Name: "Canonical Album"},
		})
		return err
	}))
	canonical, err := db.Read().GetTrackBySpotifyID(ctx, "canonical")
	check(t, err)
	lead, err := db.Read().GetArtistBySpotifyID(ctx, "lead")
	check(t, err)
	check(t, db.Write(ctx, func(tx *storage.Tx) error { return tx.SetArtistBlacklisted(ctx, owner, lead.ID, true) }))

	uploads := fstest.MapFS{"synthetic.json": {Data: []byte(`[
		{"endTime":"2020-01-01 10:00","artistName":"Lead","trackName":"Song","msPlayed":40000},
		{"endTime":"2020-01-01 10:00:59","artistName":"Lead","trackName":"Song","msPlayed":40000},
		{"endTime":"2020-01-01 10:01","artistName":"Lead","trackName":"Song","msPlayed":40000},
		{"endTime":"2020-01-01 10:03","artistName":"Lead","trackName":"Missing","msPlayed":40000}
	]`)}}
	faultDB, err := sql.Open("sqlite", path)
	check(t, err)
	defer faultDB.Close()
	_, err = faultDB.ExecContext(ctx, `CREATE TRIGGER fail_second_import BEFORE INSERT ON history_imported_listens
		WHEN (SELECT count(*) FROM history_imported_listens) = 1
		BEGIN SELECT RAISE(ABORT, 'synthetic write fault'); END`)
	check(t, err)
	if err := engine.Run(ctx, job, uploads, []string{"synthetic.json"}); err == nil {
		t.Fatal("expected second listen to fail")
	}
	cp, err := store.Checkpoint(ctx, job)
	check(t, err)
	if want := (historyimport.Checkpoint{Validated: true, TotalRows: 4}); cp != want {
		t.Fatalf("checkpoint after failure = %+v, want %+v", cp, want)
	}
	assertNoRows(t, func() error { _, err := db.Read().GetTrackBySpotifyID(ctx, "release"); return err }())
	counts, err := db.Read().CountUserListensByVisibility(ctx, owner)
	check(t, err)
	if len(counts) != 0 || resolver.resolved != 2 || resolver.prepared != 1 {
		t.Fatalf("failed run stored counts %+v, resolved %d, prepared %d", counts, resolver.resolved, resolver.prepared)
	}
	_, err = faultDB.ExecContext(ctx, "DROP TRIGGER fail_second_import")
	check(t, err)
	check(t, faultDB.Close())
	check(t, db.Close())

	db = openStore(t, path)
	store = New(db)
	resolver = &testResolver{store: store}
	engine.Sink, engine.Cache, engine.Planner, engine.Resolver = store, store, store, resolver
	check(t, engine.Run(ctx, job, uploads, []string{"synthetic.json"}))
	check(t, engine.Run(ctx, job, nil, nil))
	if resolver.resolved != 0 || resolver.prepared != 0 {
		t.Fatalf("restart repeated resolve/preparation: %+v", resolver)
	}
	cp, err = store.Checkpoint(ctx, job)
	check(t, err)
	if !cp.Done || cp.NextRow != 4 {
		t.Fatalf("final checkpoint = %+v", cp)
	}
	row, err := store.GetJob(ctx, "owner", parseJobID(t, job))
	check(t, err)
	if row.Position != 4 || row.Total != nullableID(4) || row.Status != "progress" ||
		row.RetryAtMS != nullableID(42) || row.MetadataJSON != `{"scheduler":"kept"}` {
		t.Fatalf("job progress and scheduler state = %+v", row)
	}
	track, err := db.Read().GetTrackBySpotifyID(ctx, "release")
	check(t, err)
	album, err := db.Read().GetAlbumBySpotifyID(ctx, "edition")
	check(t, err)
	catalog, err := store.LookupCatalogTrack(ctx, track.SpotifyID)
	check(t, err)
	if catalog == nil || !reflect.DeepEqual(catalog.ArtistIDs, []string{"lead", "guest"}) || catalog.ISRC != "USX123" ||
		album.CoverURL != "https://example.test/cover" || track.MergedInto != nullableID(canonical.ID) {
		t.Fatalf("persisted catalog = %+v, %+v, %+v", catalog, album, track)
	}
	leadAfterImport, err := db.Read().GetArtistBySpotifyID(ctx, "lead")
	check(t, err)
	if leadAfterImport.MetadataJSON != lead.MetadataJSON {
		t.Fatalf("existing artist metadata changed to %s", leadAfterImport.MetadataJSON)
	}
	first := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC).UnixMilli()
	user, err := db.Read().GetUserBySpotifyID(ctx, "owner")
	check(t, err)
	if user.FirstListenedAtMS != nullableID(first) {
		t.Fatalf("earliest play = %+v", user.FirstListenedAtMS)
	}
	for i := int64(1); i <= 2; i++ {
		listen, err := db.Read().GetListen(ctx, storedb.GetListenParams{ID: i, UserID: owner})
		check(t, err)
		if listen.OriginalTrackID != track.ID || listen.TrackID != canonical.ID || listen.AlbumID != nullableID(album.ID) ||
			listen.PrimaryArtistID != nullableID(lead.ID) || !listen.ArtistBlacklisted || listen.Removed ||
			listen.PlayedAtMS != first+(i-1)*60_000 || listen.DurationMS != 123000 {
			t.Fatalf("listen %d = %+v", i, listen)
		}
		credits, err := db.Read().ListListenArtists(ctx, []int64{i})
		check(t, err)
		if len(credits) != 2 || credits[0].SpotifyID != "lead" || credits[1].SpotifyID != "guest" {
			t.Fatalf("listen %d credits = %+v", i, credits)
		}
	}
	counts, err = db.Read().CountUserListensByVisibility(ctx, owner)
	check(t, err)
	if len(counts) != 1 || counts[0].Count != 2 {
		t.Fatalf("expected exactly two plays: %+v", counts)
	}
}

func TestImportReusesUnchangedCatalog(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "history.sqlite")
	db := openStore(t, path)
	owner := createUser(t, db, "owner")
	job := createJob(t, db, owner, "owner", string(historyimport.Extended))
	store := New(db)
	check(t, spotifydb.New(db).WithIngestion(ctx, func(tx spotify.IngestionTx) error {
		_, err := tx.UpsertTrack(ctx, spotify.Track{
			ID: "release", Name: "Release", ISRC: "USABC1234567", DurationMS: 120000,
			Album:   spotify.Album{ID: "edition", Name: "Edition"},
			Artists: []spotify.ArtistCredit{{ID: "lead", Name: "Lead"}, {ID: "guest", Name: "Guest"}},
		})
		return err
	}))
	catalog, err := store.LookupCatalogTrack(ctx, "release")
	check(t, err)
	if catalog == nil {
		t.Fatal("expected reusable release")
	}
	audit, err := sql.Open("sqlite", path)
	check(t, err)
	defer audit.Close()
	_, err = audit.ExecContext(ctx, `
		CREATE TRIGGER unchanged_album BEFORE UPDATE ON albums
		BEGIN SELECT RAISE(ABORT, 'unchanged album'); END;
		CREATE TRIGGER unchanged_track BEFORE UPDATE ON tracks
		BEGIN SELECT RAISE(ABORT, 'unchanged track'); END;
		CREATE TRIGGER unchanged_credit BEFORE DELETE ON track_artists
		BEGIN SELECT RAISE(ABORT, 'unchanged track credit'); END;
	`)
	check(t, err)
	check(t, store.Commit(ctx, job, historyimport.Batch{
		After:      historyimport.Checkpoint{Validated: true, TotalRows: 1, NextRow: 1, Done: true},
		Candidates: []historyimport.Candidate{{Track: *catalog, PlayedAtMS: 1735689600000}},
	}))
	listen, err := db.Read().GetListen(ctx, storedb.GetListenParams{ID: 1, UserID: owner})
	check(t, err)
	credits, err := db.Read().ListListenArtists(ctx, []int64{listen.ID})
	check(t, err)
	if len(credits) != 2 || credits[0].SpotifyID != "lead" || credits[1].SpotifyID != "guest" {
		t.Fatalf("recorded credits = %+v", credits)
	}
}

func assertNoRows(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected no rows, got %v", err)
	}
}

func parseJobID(t *testing.T, job historyimport.Job) int64 {
	t.Helper()
	id, err := strconv.ParseInt(job.ID, 10, 64)
	check(t, err)
	return id
}

func TestOwnedJobsCacheAndCheckpointCAS(t *testing.T) {
	ctx := t.Context()
	db := openStore(t, filepath.Join(t.TempDir(), "history.sqlite"))
	owner := createUser(t, db, "owner")
	other := createUser(t, db, "other")
	a := createJob(t, db, owner, "owner", string(historyimport.Extended))
	b := createJob(t, db, owner, "owner", string(historyimport.Privacy))
	createJob(t, db, owner, "owner", "unrelated")
	createJob(t, db, other, "other", string(historyimport.Extended))
	store := New(db)
	jobs, err := store.ListJobs(ctx, "owner", 0, 1)
	check(t, err)
	if len(jobs) != 1 || jobs[0].ID != parseJobID(t, b) {
		t.Fatalf("first owned page = %+v", jobs)
	}
	jobs, err = store.ListJobs(ctx, "owner", jobs[0].ID, 1000)
	check(t, err)
	if len(jobs) != 1 || jobs[0].ID != parseJobID(t, a) {
		t.Fatalf("second owned page = %+v", jobs)
	}
	impostor := a
	impostor.UserID = "other"
	_, err = store.GetJob(ctx, "other", parseJobID(t, a))
	assertNoRows(t, err)
	_, err = store.Checkpoint(ctx, impostor)
	assertNoRows(t, err)
	_, err = store.LoadPlan(ctx, impostor)
	assertNoRows(t, err)
	checkpoint := historyimport.Checkpoint{Validated: true}
	assertNoRows(t, store.Commit(ctx, impostor, historyimport.Batch{After: checkpoint}))
	key := historyimport.Lookup{ID: "requested"}
	assertNoRows(t, store.SaveResolution(ctx, impostor, key, historyimport.Resolution{}))
	_, _, err = store.LoadResolution(ctx, impostor, key)
	assertNoRows(t, err)
	track := &historyimport.Track{ID: "returned", ISRC: "USABC"}
	check(t, store.SaveResolution(ctx, a, key, historyimport.Resolution{Track: track}))
	check(t, store.SaveResolution(ctx, a, key, historyimport.Resolution{Track: track, Prepared: true}))
	check(t, store.SaveResolution(ctx, a, key, historyimport.Resolution{Track: &historyimport.Track{ID: "stale"}}))
	cached, ok, err := store.LoadResolution(ctx, a, key)
	check(t, err)
	if !ok || !cached.Prepared || !reflect.DeepEqual(cached.Track, track) {
		t.Fatalf("prepared result after stale save = %+v", cached)
	}
	_, ok, err = store.LoadResolution(ctx, b, key)
	check(t, err)
	if ok {
		t.Fatal("cached resolution leaked across jobs")
	}

	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() { results <- store.Commit(ctx, a, historyimport.Batch{After: checkpoint}) })
	}
	wg.Wait()
	close(results)
	var committed, conflicted int
	for err := range results {
		switch {
		case err == nil:
			committed++
		case errors.Is(err, ErrCheckpointConflict):
			conflicted++
		default:
			t.Fatal(err)
		}
	}
	if committed != 1 || conflicted != 1 {
		t.Fatalf("committed %d batches, conflicted %d", committed, conflicted)
	}
}

func TestCanceledWorkerCannotAdvanceMatchingCheckpointAfterPause(t *testing.T) {
	ctx := t.Context()
	db := openStore(t, filepath.Join(t.TempDir(), "history.sqlite"))
	owner := createUser(t, db, "owner")
	job := createJob(t, db, owner, "owner", string(historyimport.Privacy))
	store := New(db)
	before := historyimport.Checkpoint{Validated: true, TotalRows: 1}
	check(t, store.Commit(ctx, job, historyimport.Batch{After: before}))
	worker, cancel := context.WithCancel(ctx)
	cancel()

	row, err := store.GetJob(ctx, job.UserID, parseJobID(t, job))
	check(t, err)
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.UpdateImportJob(ctx, storedb.UpdateImportJobParams{
			ID: row.ID, ExpectedRevision: row.Revision, Status: "paused",
			Total: row.Total, Position: row.Position, Checkpoint: row.Checkpoint,
			RetryAtMS: row.RetryAtMS, MetadataJSON: row.MetadataJSON,
		})
		return err
	}))
	after := before
	after.NextRow, after.Done = 1, true
	err = store.Commit(worker, job, historyimport.Batch{Before: before, After: after})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled worker commit returned %v", err)
	}
	actual, err := store.Checkpoint(ctx, job)
	check(t, err)
	if actual != before {
		t.Fatalf("canceled worker advanced checkpoint to %+v", actual)
	}
}

func TestExtendedPlanningAndRawMoves(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "history.sqlite")
	db := openStore(t, path)
	owner := createUser(t, db, "owner")
	other := createUser(t, db, "other")
	job := createJob(t, db, owner, "owner", string(historyimport.Extended))
	store := New(db)
	at := int64(1_600_000_000_000)
	var moved, blocked, changed, foreign, exact, imported, boundary, last int64
	check(t, db.Write(ctx, func(tx *storage.Tx) (err error) {
		root, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "root", ISRC: nullableText("USROOT")})
		if err != nil {
			return err
		}
		alias, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "alias"})
		if err != nil {
			return err
		}
		if err := tx.MergeTracks(ctx, alias.ID, root.ID); err != nil {
			return err
		}
		input := storage.ListenInput{UserID: owner, OriginalTrackID: alias.ID}
		insert := func(trackID, played int64, removed bool, blacklisted bool) (int64, error) {
			input.OriginalTrackID, input.PlayedAt = trackID, time.UnixMilli(played)
			input.Removed, input.ArtistBlacklisted = removed, &blacklisted
			return tx.InsertListen(ctx, input)
		}
		if moved, err = insert(alias.ID, at, true, true); err != nil {
			return err
		}
		if blocked, err = insert(alias.ID, at+400_000, false, false); err != nil {
			return err
		}
		if changed, err = insert(alias.ID, at+600_000, true, false); err != nil {
			return err
		}
		// Different release shares the canonical root at the move target.
		if _, err := insert(root.ID, at-120_000, false, false); err != nil {
			return err
		}
		// A raw-alias neighbor exactly at the exclusive boundary permits the move.
		if boundary, err = insert(alias.ID, at-90_000, false, false); err != nil {
			return err
		}
		// Removed raw-alias neighbor blocks the second move.
		if _, err := insert(alias.ID, at+280_001, true, false); err != nil {
			return err
		}
		// More than one read page at one timestamp exercises tuple pagination.
		for range 300 {
			if exact, err = insert(root.ID, at+900_000, false, false); err != nil {
				return err
			}
		}
		for i := range 50 {
			if last, err = insert(root.ID, at+800_000+int64(i), false, false); err != nil {
				return err
			}
		}
		if imported, err = insert(root.ID, at+950_000, false, false); err != nil {
			return err
		}
		if err := tx.MarkHistoryImportedListen(ctx, imported); err != nil {
			return err
		}
		input.UserID = other
		foreign, err = insert(alias.ID, at, false, false)
		return err
	}))
	ids := []string{"alias", "requested"}
	for i := range 1100 {
		ids = append(ids, fmt.Sprintf("missing-%d", i))
	}
	check(t, store.SaveResolution(ctx, job, historyimport.Lookup{ID: "requested"}, historyimport.Resolution{
		Track: &historyimport.Track{ID: "returned", ISRC: "USROOT"},
	}))
	state, err := store.ReadPlanningState(ctx, job, historyimport.PlanningQuery{
		FromMS: at - 120_000, ToMS: at + 900_000, TrackIDs: ids, ExportTimes: []int64{at + 900_000},
	})
	check(t, err)
	id := func(id int64) string { return strconv.FormatInt(id, 10) }
	if len(state.Listens) != 356 || state.Listens[0].PlayedAtMS != at-120_000 ||
		len(state.NewestPolled) != 50 || !state.NewestPolled[id(last)] || state.NewestPolled[id(exact)] ||
		state.NewestPolled[id(imported)] ||
		state.Tracks["alias"].MergedInto != "root" || state.Tracks["root"].ISRC != "USROOT" ||
		state.Tracks["requested"].MergedInto != "returned" || state.Tracks["returned"].ISRC != "USROOT" {
		t.Fatalf("planning read: %d listens, newest %v, track facts %+v", len(state.Listens), state.NewestPolled, state.Tracks)
	}
	if state.Listens[1] != (historyimport.StoredListen{ID: id(boundary), TrackID: "alias", PlayedAtMS: at - 90_000}) {
		t.Fatalf("raw listen identity = %+v", state.Listens[1])
	}
	// The production matcher still sees the raw release with recording metadata.
	planned, err := historyimport.PlanExtended(ctx, 1, []historyimport.ExportPlay{
		{Row: 0, TrackID: "requested", ReportedMS: at, StoppedMS: at - 120_000, MSPlayed: 45000},
	}, historyimport.PlanningState{Tracks: state.Tracks, Listens: []historyimport.StoredListen{
		{ID: id(moved), TrackID: "alias", PlayedAtMS: at},
	}})
	check(t, err)
	if planned.Matched != 1 || len(planned.Plays) != 0 || len(planned.Moves) != 1 {
		t.Fatalf("recording parity = %+v", planned)
	}
	planned.TotalRows = 310
	planned.Moves = append(planned.Moves,
		historyimport.ListenMove{ID: id(blocked), FromMS: at + 400_000, ToMS: at + 280_000},
		historyimport.ListenMove{ID: id(changed), FromMS: at + 600_001, ToMS: at + 480_000},
		historyimport.ListenMove{ID: id(foreign), FromMS: at, ToMS: at - 120_000},
	)
	for i := range 300 {
		planned.Plays = append(planned.Plays, historyimport.PlannedPlay{Row: int64(i + 10), TrackID: "requested", PlayedAtMS: at + int64(i)})
	}
	winner, err := store.SavePlan(ctx, job, planned)
	check(t, err)
	if !reflect.DeepEqual(winner, planned) {
		t.Fatalf("saved a different plan: %+v", winner)
	}
	check(t, db.Close())
	db = openStore(t, path)
	store = New(db)
	winner, err = store.SavePlan(ctx, job, historyimport.Plan{})
	check(t, err)
	if !reflect.DeepEqual(winner, planned) {
		t.Fatal("retained plan changed after restart")
	}
	check(t, store.Commit(ctx, job, historyimport.Batch{After: historyimport.Checkpoint{Validated: true, TotalRows: planned.TotalRows}}))
	cp, err := store.Checkpoint(ctx, job)
	check(t, err)
	batch := historyimport.Batch{Before: cp, After: cp, Moves: winner.Moves}
	batch.After.NextMove = len(winner.Moves)
	check(t, store.Commit(ctx, job, batch))
	for _, expected := range []struct {
		id, user, time       int64
		removed, blacklisted bool
	}{
		{moved, owner, at - 120_000, true, true},
		{blocked, owner, at + 400_000, false, false},
		{changed, owner, at + 600_000, true, false},
		{foreign, other, at, false, false},
	} {
		got, err := db.Read().GetListen(ctx, storedb.GetListenParams{ID: expected.id, UserID: expected.user})
		check(t, err)
		if got.PlayedAtMS != expected.time || got.Removed != expected.removed || got.ArtistBlacklisted != expected.blacklisted ||
			got.OriginalTrackID == got.TrackID {
			t.Fatalf("listen %d after moves = %+v", expected.id, got)
		}
	}
}

func TestExtendedDuplicatesIncludeRemovedRequestedRelease(t *testing.T) {
	ctx := t.Context()
	db := openStore(t, filepath.Join(t.TempDir(), "history.sqlite"))
	owner := createUser(t, db, "owner")
	job := createJob(t, db, owner, "owner", string(historyimport.Extended))
	store := New(db)
	at := int64(1_600_000_000_000)
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		canonical, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "older-root"})
		if err != nil {
			return err
		}
		requested, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "requested"})
		if err != nil {
			return err
		}
		if err := tx.MergeTracks(ctx, requested.ID, canonical.ID); err != nil {
			return err
		}
		_, err = tx.InsertListen(ctx, storage.ListenInput{
			UserID: owner, OriginalTrackID: requested.ID, PlayedAt: time.UnixMilli(at), Removed: true,
		})
		return err
	}))
	track := historyimport.Track{ID: "returned", ArtistIDs: []string{"lead"}, DurationMS: 60000}
	cp := historyimport.Checkpoint{Validated: true, TotalRows: 2}
	check(t, store.Commit(ctx, job, historyimport.Batch{After: cp}))
	check(t, store.Commit(ctx, job, historyimport.Batch{
		Before: cp,
		After:  historyimport.Checkpoint{Validated: true, TotalRows: 2, NextRow: 2, Done: true},
		Candidates: []historyimport.Candidate{
			{Track: track, RequestedID: "requested", PlayedAtMS: at + 29_999},
			{Track: track, RequestedID: "requested", PlayedAtMS: at + 30_000},
		},
	}))
	counts, err := db.Read().CountUserListensByVisibility(ctx, owner)
	check(t, err)
	if len(counts) != 2 || counts[0].Count != 1 || counts[1].Count != 1 || counts[0].FirstPlayedAtMS != at+30_000 {
		t.Fatalf("found wrong duplicate window or visibility: %+v", counts)
	}
}
