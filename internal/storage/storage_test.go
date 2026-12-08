package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type fixture struct {
	user, other, track, album, artist, guestArtist int64
}

func openTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "listens ?#.sqlite")
	db := mustOpen(t, path)
	t.Cleanup(func() { must(t, db.Close()) })
	return db, path
}

func mustOpen(t *testing.T, path string) *Store {
	t.Helper()
	db, err := Open(t.Context(), path)
	must(t, err)
	return db
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func createFixture(t *testing.T, db *Store) fixture {
	t.Helper()
	ctx := t.Context()
	var f fixture
	must(t, db.Write(ctx, func(tx *Tx) error {
		user, err := tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "user", DisplayName: "User", Admin: true})
		if err != nil {
			return err
		}
		other, err := tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "other", DisplayName: "Other"})
		if err != nil {
			return err
		}
		album, err := tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{SpotifyID: "album", Name: "Album", CoverURL: "https://example.test/cover"})
		if err != nil {
			return err
		}
		artist, err := tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: "artist", Name: "Primary"})
		if err != nil {
			return err
		}
		guest, err := tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: "guest", Name: "Guest"})
		if err != nil {
			return err
		}
		track, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
			SpotifyID: "track", Name: "Track", AlbumID: asID(album.ID), DurationMS: 2000, ISRC: asText("us-abc-12-12345"),
		})
		f = fixture{user: user.ID, other: other.ID, track: track.ID, album: album.ID, artist: artist.ID, guestArtist: guest.ID}
		return err
	}))
	return f
}

func asID(id int64) sql.NullInt64 {
	return sql.NullInt64{Int64: id, Valid: true}
}

func asText(value string) sql.NullString {
	return sql.NullString{String: value, Valid: true}
}

func (f fixture) listen(at time.Time) ListenInput {
	return ListenInput{
		UserID: f.user, OriginalTrackID: f.track, AlbumID: asID(f.album), PrimaryArtistID: asID(f.artist),
		ArtistIDs: []int64{f.artist, f.guestArtist}, PlayedAt: at, DurationMS: 1234,
	}
}

func insert(t *testing.T, db *Store, params ListenInput) int64 {
	t.Helper()
	var id int64
	must(t, db.Write(t.Context(), func(tx *Tx) (err error) {
		id, err = tx.InsertListen(t.Context(), params)
		return err
	}))
	return id
}

func readHistory(t *testing.T, db *Store, q HistoryQuery) HistoryPage {
	t.Helper()
	page, err := db.ListHistory(t.Context(), q)
	must(t, err)
	return page
}

func listenIDs(page HistoryPage) []int64 {
	ids := make([]int64, 0, len(page.Listens))
	for _, listen := range page.Listens {
		ids = append(ids, listen.ID)
	}
	return ids
}

func TestHistoryPaginationAndOwnedVisibility(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	f := createFixture(t, db)
	at := time.Date(2026, 2, 1, 23, 30, 0, 0, time.FixedZone("east", 7200))
	one := insert(t, db, f.listen(at))
	two := insert(t, db, f.listen(at))
	three := insert(t, db, f.listen(at))
	foreignInput := f.listen(at)
	foreignInput.UserID = f.other
	foreign := insert(t, db, foreignInput)
	older := insert(t, db, f.listen(at.Add(-time.Millisecond)))

	filter := HistoryQuery{UserID: f.user, PageSize: 2}
	first := readHistory(t, db, filter)
	if got, want := listenIDs(first), []int64{three, two}; !reflect.DeepEqual(got, want) || first.Next == nil {
		t.Fatalf("first page = %v, cursor %v, want %v and a cursor", got, first.Next, want)
	}
	if got := first.Listens[0]; got.PlayedAt.Location() != time.UTC || !got.PlayedAt.Equal(at) ||
		got.AlbumSpotifyID != "album" || got.DurationMS != 1234 ||
		!reflect.DeepEqual(got.Artists, []ArtistCredit{{"artist", "Primary"}, {"guest", "Guest"}}) {
		t.Fatalf("playback fields = %+v", got)
	}
	// A backdated insertion can still be found on later pages. Other new plays
	// are ahead of the existing cursor and appear when restarting pagination.
	insert(t, db, f.listen(at.Add(time.Minute)))
	filter.Before = first.Next
	second := readHistory(t, db, filter)
	if got, want := listenIDs(second), []int64{one, older}; !reflect.DeepEqual(got, want) || second.Next != nil {
		t.Fatalf("second page = %v, cursor %v, want %v and no cursor", got, second.Next, want)
	}

	from, until := at.Add(-time.Millisecond), at.Add(time.Nanosecond)
	filter = HistoryQuery{UserID: f.user, Start: &from, End: &until}
	if got, want := listenIDs(readHistory(t, db, filter)), []int64{three, two, one}; !reflect.DeepEqual(got, want) {
		t.Fatalf("interval found %v, want %v", got, want)
	}
	filter.End = &at
	if got := listenIDs(readHistory(t, db, filter)); len(got) != 0 {
		t.Fatalf("exclusive window returned %v", got)
	}

	changed, err := db.SetListensRemoved(ctx, f.user, []int64{one, foreign, one, 99999}, true)
	must(t, err)
	if changed != 1 {
		t.Fatalf("removed %d rows, want 1", changed)
	}
	must(t, db.Write(ctx, func(tx *Tx) error { return tx.SetArtistBlacklisted(ctx, f.user, f.artist, true) }))
	if visible := readHistory(t, db, HistoryQuery{UserID: f.user}); len(visible.Listens) != 0 {
		t.Fatalf("visible while blacklisted: %+v", visible)
	}
	removed := readHistory(t, db, HistoryQuery{UserID: f.user, RemovedOnly: true})
	if got := removed.Listens; len(got) != 1 || got[0].ID != one || !got[0].Removed {
		t.Fatalf("removed history = %+v", got)
	}
	changed, err = db.SetListensRemoved(ctx, f.user, []int64{one}, false)
	must(t, err)
	if changed != 1 {
		t.Fatalf("restored %d rows, want 1", changed)
	}
	row, err := db.Read().GetListen(ctx, storedb.GetListenParams{UserID: f.user, ID: one})
	must(t, err)
	if row.Removed || !row.ArtistBlacklisted {
		t.Fatalf("restored visibility flags = %+v", row)
	}
	if got := listenIDs(readHistory(t, db, HistoryQuery{UserID: f.other})); !reflect.DeepEqual(got, []int64{foreign}) {
		t.Fatalf("other user's visible history = %v", got)
	}
	must(t, db.Write(ctx, func(tx *Tx) error { return tx.SetArtistBlacklisted(ctx, f.user, f.artist, false) }))
	if visible := readHistory(t, db, HistoryQuery{UserID: f.user}); len(visible.Listens) != 5 {
		t.Fatalf("visible after unblacklist = %+v", visible)
	}
}

func TestMergeKeepsPlaybackFactsAndDuplicateLookup(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	f := createFixture(t, db)
	at := time.Now().UTC().Truncate(time.Millisecond)
	play := f.listen(at)
	play.Removed = true
	original := insert(t, db, play)
	var canonicalID int64
	must(t, db.Write(ctx, func(tx *Tx) error {
		tracks, err := tx.ListTracksByISRC(ctx, asText("USABC1212345"))
		if err != nil {
			return err
		}
		if len(tracks) != 1 || tracks[0].ID != f.track {
			return fmt.Errorf("normalized ISRC lookup returned %+v", tracks)
		}
		second, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "second", Name: "Alternate"})
		if err != nil {
			return err
		}
		canonical, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "canonical", Name: "Canonical", DurationMS: 9999})
		if err != nil {
			return err
		}
		canonicalID = canonical.ID
		if err := tx.MergeTracks(ctx, f.track, second.ID); err != nil {
			return err
		}
		if err := tx.MergeTracks(ctx, second.ID, canonical.ID); err != nil {
			return err
		}
		if err := tx.MergeTracks(ctx, canonical.ID, f.track); err != nil {
			return err
		}

		play.OriginalTrackID = canonical.ID
		play.PlayedAt = at.Add(899 * time.Millisecond)
		id, added, err := tx.InsertListenIfNew(ctx, play, time.Second)
		if err != nil {
			return err
		}
		if added || id != original {
			return fmt.Errorf("duplicate returned (%d, %t), want (%d, false)", id, added, original)
		}
		play.PlayedAt = at.Add(time.Second)
		id, added, err = tx.InsertListenIfNew(ctx, play, time.Second)
		if err != nil {
			return err
		}
		if !added || id == original {
			return fmt.Errorf("duplicate at exclusive window edge returned (%d, %t)", id, added)
		}
		return nil
	}))
	resolved, err := db.CanonicalTrackID(ctx, f.track)
	must(t, err)
	if resolved != canonicalID {
		t.Fatalf("canonical ID = %d, want %d", resolved, canonicalID)
	}
	stored, err := db.Read().GetListen(ctx, storedb.GetListenParams{UserID: f.user, ID: original})
	must(t, err)
	if stored.TrackID != canonicalID || stored.OriginalTrackID != f.track || stored.PrimaryArtistID != asID(f.artist) {
		t.Fatalf("listen identities = %+v", stored)
	}
	result := readHistory(t, db, HistoryQuery{UserID: f.user, RemovedOnly: true})
	if len(result.Listens) != 2 {
		t.Fatalf("merged history returned %d listens, want 2", len(result.Listens))
	}
	if got := result.Listens[1]; got.ID != original || got.TrackSpotifyID != "canonical" || got.TrackName != "Canonical" ||
		got.AlbumSpotifyID != "album" || got.DurationMS != 1234 || len(got.Artists) != 2 || got.Artists[0].SpotifyID != "artist" {
		t.Fatalf("merged history = %+v", got)
	}
}

func TestImportBatchRollbackAndResume(t *testing.T) {
	db, path := openTestStore(t)
	ctx := t.Context()
	f := createFixture(t, db)
	play := f.listen(time.Now())
	var job storedb.ImportJob
	must(t, db.Write(ctx, func(tx *Tx) (err error) {
		job, err = tx.CreateImportJob(ctx, storedb.CreateImportJobParams{
			UserID: f.user, Kind: "full-privacy", Status: "progress", UploadPath: asText("retained.json"), MetadataJSON: "{}",
		})
		return err
	}))
	injected := errors.New("batch failed")
	writeBatch := func(db *Store, finish error) error {
		return db.Write(ctx, func(tx *Tx) error {
			if _, err := tx.InsertListen(ctx, play); err != nil {
				return err
			}
			if _, err := tx.UpdateImportJob(ctx, storedb.UpdateImportJobParams{
				ID: job.ID, ExpectedRevision: job.Revision, Status: "progress", Position: 1, Checkpoint: "entry-1", MetadataJSON: "{}",
			}); err != nil {
				return err
			}
			if err := tx.PutMigrationCheckpoint(ctx, storedb.PutMigrationCheckpointParams{Name: "source-listens", Position: "mongo-key"}); err != nil {
				return err
			}
			return finish
		})
	}
	if err := writeBatch(db, injected); !errors.Is(err, injected) {
		t.Fatalf("rolled back batch error = %v, want %v", err, injected)
	}
	must(t, db.Close())
	reopened := mustOpen(t, path)
	defer reopened.Close()
	stored, err := reopened.Read().GetImportJob(ctx, job.ID)
	must(t, err)
	if stored.Position != 0 || len(readHistory(t, reopened, HistoryQuery{UserID: f.user}).Listens) != 0 {
		t.Fatalf("partial import batch persisted: %+v", stored)
	}
	if _, err := reopened.Read().GetMigrationCheckpoint(ctx, "source-listens"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rolled back migration checkpoint error = %v", err)
	}
	must(t, writeBatch(reopened, nil))
	if err := writeBatch(reopened, nil); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stale revision write error = %v", err)
	}
	stored, err = reopened.Read().GetImportJob(ctx, job.ID)
	must(t, err)
	checkpoint, err := reopened.Read().GetMigrationCheckpoint(ctx, "source-listens")
	must(t, err)
	if stored.Position != 1 || stored.Checkpoint != "entry-1" || stored.UploadPath != asText("retained.json") ||
		checkpoint != "mongo-key" || len(readHistory(t, reopened, HistoryQuery{UserID: f.user}).Listens) != 1 {
		t.Fatalf("inconsistent import progress after retry: %+v, migration checkpoint %q", stored, checkpoint)
	}
}

func TestConcurrentWritesHistoryAndOnlineBackup(t *testing.T) {
	db, source := openTestStore(t)
	ctx := t.Context()
	f := createFixture(t, db)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	insert(t, db, f.listen(at))

	ready := make(chan struct{})
	release := make(chan struct{})
	txDone := make(chan error, 1)
	go func() {
		txDone <- db.Write(ctx, func(tx *Tx) error {
			_, err := tx.InsertListen(ctx, f.listen(at.Add(time.Second)))
			close(ready)
			<-release
			return err
		})
	}()
	select {
	case <-ready:
	case err := <-txDone:
		t.Fatalf("background writer failed to start: %v", err)
	}
	released := false
	defer func() {
		if !released {
			close(release)
			<-txDone
		}
	}()

	snapshot := filepath.Join(t.TempDir(), "backup ?.sqlite")
	backupContext, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	must(t, BackupFile(backupContext, source, snapshot))
	if err := db.Backup(backupContext, snapshot); !errors.Is(err, os.ErrExist) {
		t.Fatalf("backup overwrite error = %v", err)
	}

	close(release)
	released = true
	must(t, <-txDone)

	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for worker := range 3 {
		wg.Go(func() {
			for i := range 12 {
				err := db.Write(ctx, func(tx *Tx) error {
					play := f.listen(at.Add(time.Duration(i+2) * time.Second))
					_, _, err := tx.InsertListenIfNew(ctx, play, 0)
					return err
				})
				if err != nil {
					errs <- fmt.Errorf("writer %d: %w", worker, err)
					return
				}
			}
		})
	}
	for worker := range 2 {
		wg.Go(func() {
			for range 15 {
				page, err := db.ListHistory(ctx, HistoryQuery{UserID: f.user})
				if err != nil {
					errs <- fmt.Errorf("reader %d: %w", worker, err)
					return
				}
				for _, play := range page.Listens {
					if len(play.Artists) != 2 {
						errs <- fmt.Errorf("reader %d saw partially written credits: %+v", worker, play)
						return
					}
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if got := len(readHistory(t, db, HistoryQuery{UserID: f.user}).Listens); got != 14 {
		t.Fatalf("live database contains %d listens, want 14", got)
	}
	checkpoint, err := db.Checkpoint(ctx)
	must(t, err)
	if checkpoint.Busy || checkpoint.LogFrames != checkpoint.CheckpointedFrames {
		t.Fatalf("checkpoint after readers finished: %+v", checkpoint)
	}
	copy := mustOpen(t, snapshot)
	defer copy.Close()
	if got := len(readHistory(t, copy, HistoryQuery{UserID: f.user}).Listens); got != 1 {
		t.Fatalf("backup contains %d committed listens, want 1", got)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	absent := filepath.Join(t.TempDir(), "cancelled.sqlite")
	if err := db.Backup(cancelled, absent); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled backup error = %v", err)
	}
	if _, err := os.Stat(absent); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled backup destination status = %v", err)
	}
}
