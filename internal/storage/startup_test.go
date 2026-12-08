package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOpenRejectsNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future.sqlite")
	db := mustOpen(t, path)
	var future int64
	must(t, db.writer.QueryRowContext(t.Context(), `
		INSERT INTO goose_db_version (version_id, is_applied)
		SELECT MAX(version_id) + 1, TRUE FROM goose_db_version
		RETURNING version_id
	`).Scan(&future))
	must(t, db.Close())

	older, err := Open(t.Context(), path)
	if err == nil {
		older.Close()
		t.Fatal("opened a database with a newer schema")
	}
	if want := fmt.Sprintf("database schema version %d is newer than this binary supports (%d)", future, future-1); !strings.Contains(err.Error(), want) {
		t.Fatalf("Open error = %v, want %q", err, want)
	}
}

func TestConcurrentOpenInitializesFreshDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fresh.sqlite")
	const workers = 12
	start := make(chan struct{})
	results := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			<-start
			db, err := Open(t.Context(), path)
			if err == nil {
				err = db.Close()
			}
			results <- err
		})
	}
	close(start)
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Error(err)
		}
	}

	db := mustOpen(t, path)
	defer db.Close()
	var duplicateVersions int
	must(t, db.readers.QueryRowContext(t.Context(), `
		SELECT COUNT(*) - COUNT(DISTINCT version_id) FROM goose_db_version
	`).Scan(&duplicateVersions))
	if duplicateVersions != 0 {
		t.Fatalf("Goose recorded %d duplicate migrations", duplicateVersions)
	}
}

func TestOpenCancelsWhileWaitingForStartupLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locked.sqlite")
	lock, err := openFileLock(path + ".startup")
	must(t, err)
	defer lock.Close()
	tx, err := beginStartupLock(t.Context(), lock)
	must(t, err)
	defer tx.Rollback()

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	db, err := Open(ctx, path)
	if err == nil {
		db.Close()
		t.Fatal("opened a database while the startup lock was held")
	}
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "acquire startup lock") {
		t.Fatalf("Open error = %v, want startup lock deadline", err)
	}

	must(t, tx.Rollback())
	db = mustOpen(t, path)
	must(t, db.Close())
}

func TestApplicationLockPreventsConcurrentWorkerOwners(t *testing.T) {
	path := filepath.Join(t.TempDir(), "listens.sqlite")
	release, err := LockApplication(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	wait, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if second, err := LockApplication(wait, path); !errors.Is(err, context.DeadlineExceeded) {
		if second != nil {
			_ = second()
		}
		t.Fatalf("second application lock returned %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	second, err := LockApplication(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := second(); err != nil {
		t.Fatal(err)
	}
}

func TestWALSizeLimitAfterReset(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	_, err := db.writer.ExecContext(ctx, "CREATE TABLE wal_test (data BLOB)")
	must(t, err)
	_, err = db.writer.ExecContext(ctx, "INSERT INTO wal_test VALUES (zeroblob(?))", walSizeLimitBytes+1024*1024)
	must(t, err)
	size, err := db.WALSize()
	must(t, err)
	if size <= walSizeLimitBytes {
		t.Fatalf("WAL peaked at %d bytes, need more than the %d-byte limit to test reset", size, walSizeLimitBytes)
	}

	checkpoint, err := db.Checkpoint(ctx)
	must(t, err)
	if checkpoint.Busy || checkpoint.LogFrames != checkpoint.CheckpointedFrames {
		t.Fatalf("checkpoint did not copy all WAL frames: %+v", checkpoint)
	}
	_, err = db.writer.ExecContext(ctx, "INSERT INTO wal_test VALUES (NULL)")
	must(t, err)
	size, err = db.WALSize()
	must(t, err)
	if size > walSizeLimitBytes {
		t.Fatalf("WAL retained %d bytes after reset, want at most %d", size, walSizeLimitBytes)
	}
}
