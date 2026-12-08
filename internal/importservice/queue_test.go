package importservice

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func sendBatch(t *testing.T, s *Service, owner int64, target UploadTarget, files ...string) (storedb.ImportJob, error) {
	t.Helper()
	return s.Upload(t.Context(), owner, target, uploadRequest(t, "imports", files...))
}

func TestBatchedUploadQueuesTheWholeExportOnce(t *testing.T) {
	s, _, alice, bob := fixture(t, nil)
	files := []string{"[]", "[ ]", "[  ]"}
	start := UploadTarget{Format: historyimport.Privacy, Files: len(files), Bytes: 2 + 3 + 4}
	row, err := sendBatch(t, s, alice.ID, start, files[:2]...)
	must(t, err)
	if row.Status != StatusUploading {
		t.Fatalf("partial export status = %q", row.Status)
	}
	if got, want := fmtFiles(row), "2/3"; got != want {
		t.Fatalf("files = %s, want %s", got, want)
	}
	verifyIdle(t, s) // An unfinished export never starts.
	if _, err := s.Pause(t.Context(), alice.ID, row.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("pause while uploading = %v", err)
	}
	if _, err := sendBatch(t, s, alice.ID, UploadTarget{Format: historyimport.Privacy}, "[]"); !errors.Is(err, ErrUploadOpen) {
		t.Fatalf("second export while one is unfinished = %v", err)
	}
	if _, err := sendBatch(t, s, bob.ID, UploadTarget{ImportID: row.ID, Offset: 2}, files[2]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner append = %v", err)
	}

	// A repeated or skipped batch reports the received count instead.
	stale, err := sendBatch(t, s, alice.ID, UploadTarget{ImportID: row.ID, Offset: 1}, files[1])
	if !errors.Is(err, ErrUploadOffset) || fmtFiles(stale) != "2/3" {
		t.Fatalf("stale append = %v, %s", err, fmtFiles(stale))
	}
	if _, err := sendBatch(t, s, alice.ID, UploadTarget{ImportID: row.ID, Offset: 2}, files[2], "[]"); !errors.Is(err, ErrUploadTooLarge) {
		t.Fatalf("append beyond the declared files = %v", err)
	}
	if _, err := sendBatch(t, s, alice.ID, UploadTarget{ImportID: row.ID, Offset: 2}, "[      ]"); !errors.Is(err, ErrUploadTooLarge) {
		t.Fatalf("append beyond the declared bytes = %v", err)
	}
	done, err := sendBatch(t, s, alice.ID, UploadTarget{ImportID: row.ID, Offset: 2}, files[2])
	must(t, err)
	if done.Status != StatusQueued || fmtFiles(done) != "3/3" {
		t.Fatalf("completed export = %q %s", done.Status, fmtFiles(done))
	}
	if _, err := sendBatch(t, s, alice.ID, UploadTarget{ImportID: row.ID, Offset: 2}, files[2]); !errors.Is(err, ErrUploadOffset) {
		t.Fatalf("repeated final batch = %v", err)
	}
	dir := filepath.Join(s.dir, row.UploadPath.String)
	for i, want := range files {
		got, err := os.ReadFile(filepath.Join(dir, uploadName(i)))
		must(t, err)
		if string(got) != want {
			t.Fatalf("file %d = %q, want %q", i, got, want)
		}
	}
	entries, err := os.ReadDir(dir)
	must(t, err)
	if len(entries) != len(files) {
		t.Fatalf("export directory holds %d files", len(entries))
	}
	runOne(t, s)
	finished := status(t, s, alice.ID, row.ID, StatusDone)
	if fmtFiles(finished) != "3/3" {
		t.Fatalf("claim lost the file counts: %s", fmtFiles(finished))
	}
}

func fmtFiles(row storedb.ImportJob) string {
	files, expected := JobFiles(row)
	return fmt.Sprintf("%d/%d", files, expected)
}

func TestUploadStartRetryFindsOnlyItsOwnExport(t *testing.T) {
	s, _, alice, _ := fixture(t, nil)
	const key = "1234567890abcdef1234567890abcdef"
	target := UploadTarget{Format: historyimport.Privacy, Files: 1, Bytes: 2, Key: key}
	first, err := sendBatch(t, s, alice.ID, target, "[]")
	must(t, err)
	runOne(t, s)
	repeat, err := sendBatch(t, s, alice.ID, target, "[]")
	if !errors.Is(err, ErrUploadOffset) || repeat.ID != first.ID || repeat.Status != StatusDone {
		t.Fatalf("repeated start = job %d (%s), %v", repeat.ID, repeat.Status, err)
	}

	target.Files, target.Bytes, target.Key = 2, 4, "abcdef1234567890abcdef1234567890"
	second, err := sendBatch(t, s, alice.ID, target, "[]")
	must(t, err)
	repeat, err = sendBatch(t, s, alice.ID, target, "[]")
	if !errors.Is(err, ErrUploadOffset) || repeat.ID != second.ID || fmtFiles(repeat) != "1/2" {
		t.Fatalf("repeated partial start = job %d, %s, %v", repeat.ID, fmtFiles(repeat), err)
	}
	if _, err := sendBatch(t, s, alice.ID, UploadTarget{ImportID: second.ID, Offset: 1, Key: key}, "[]"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("append with a different key = %v", err)
	}
	target.Key = key
	if _, err := sendBatch(t, s, alice.ID, target, "[]"); !errors.Is(err, ErrInvalidUpload) {
		t.Fatalf("reuse of key with changed size = %v", err)
	}
}

func TestInFlightAppendHoldsQuotaAndProtectsCommittedFiles(t *testing.T) {
	s, _, alice, bob := fixture(t, nil)
	start := UploadTarget{Format: historyimport.Privacy, Files: 2, Bytes: 5}
	row, err := sendBatch(t, s, alice.ID, start, "[]")
	must(t, err)
	s.limits.bytes = start.Bytes
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	request := uploadRequest(t, "imports", "[ ]")
	request.Body = &gatedUpload{ReadCloser: request.Body, wait: func() {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
	}}
	target := UploadTarget{ImportID: row.ID, Offset: 1}
	done := make(chan error, 1)
	go func() {
		_, err := s.Upload(ctx, alice.ID, target, request)
		done <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("append did not open its body")
	}
	if _, err := sendBatch(t, s, bob.ID, UploadTarget{Format: historyimport.Privacy, Files: 1, Bytes: 2}, "[]"); !errors.Is(err, ErrUploadCapacity) {
		t.Errorf("second owner while capacity is reserved = %v", err)
	}
	if _, err := sendBatch(t, s, alice.ID, target, "[x]"); !errors.Is(err, ErrUploadBusy) {
		t.Errorf("parallel append = %v", err)
	}
	close(release)
	must(t, <-done)
	if _, err := sendBatch(t, s, alice.ID, target, "[x]"); !errors.Is(err, ErrUploadOffset) {
		t.Fatalf("stale append = %v", err)
	}
	received, err := os.ReadFile(filepath.Join(s.dir, row.UploadPath.String, uploadName(1)))
	must(t, err)
	if string(received) != "[ ]" {
		t.Fatalf("append left %q on disk", received)
	}
}

func TestDeclaredExportReservesStorageBeforeTransfer(t *testing.T) {
	s, _, alice, bob := fixture(t, nil)
	s.limits.bytes = 1 << 20
	if _, err := sendBatch(t, s, alice.ID, UploadTarget{Format: historyimport.Privacy, Files: 2, Bytes: 2 << 20}, "[]"); !errors.Is(err, ErrUploadCapacity) {
		t.Fatalf("oversized export = %v", err)
	}
	row, err := sendBatch(t, s, alice.ID, UploadTarget{Format: historyimport.Privacy, Files: 2, Bytes: 1<<20 - 64}, "[]")
	must(t, err)
	// Alice's remaining declared bytes stay reserved between her batches.
	if _, err := sendBatch(t, s, bob.ID, UploadTarget{Format: historyimport.Privacy}, "[]"); !errors.Is(err, ErrUploadCapacity) {
		t.Fatalf("upload into reserved space = %v", err)
	}
	// Clearing an unfinished export releases its files and reservation.
	cleared, err := s.Cleanup(t.Context(), alice.ID, row.ID)
	must(t, err)
	if cleared.Status != StatusRemoved {
		t.Fatalf("cleared status = %q", cleared.Status)
	}
	if _, err := os.Stat(filepath.Join(s.dir, row.UploadPath.String)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cleared export directory: %v", err)
	}
	stale, err := sendBatch(t, s, alice.ID, UploadTarget{ImportID: row.ID, Offset: 1}, "[]")
	if !errors.Is(err, ErrUploadOffset) || stale.Status != StatusRemoved {
		t.Fatalf("append after clearing = %v, %q", err, stale.Status)
	}
	_, err = sendBatch(t, s, bob.ID, UploadTarget{Format: historyimport.Privacy}, "[]")
	must(t, err)
}

func TestExportSizeLimitAppliesAcrossBatches(t *testing.T) {
	s, _, alice, _ := fixture(t, nil)
	target := UploadTarget{Format: historyimport.Extended, Files: MaxFiles, Bytes: MaxExportBytes + 1}
	if _, err := sendBatch(t, s, alice.ID, target, "[]"); !errors.Is(err, ErrUploadTooLarge) {
		t.Fatalf("export over the per-import size limit = %v", err)
	}
}

func TestIdleUnfinishedUploadExpires(t *testing.T) {
	s, _, alice, _ := fixture(t, nil)
	ctx := t.Context()
	row, err := sendBatch(t, s, alice.ID, UploadTarget{Format: historyimport.Extended, Files: 2, Bytes: 4}, "[]")
	must(t, err)
	must(t, s.recover(ctx)) // A restart keeps the unfinished upload resumable.
	must(t, s.expireUploads(ctx))
	status(t, s, alice.ID, row.ID, StatusUploading)
	must(t, s.db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.UpdateImportJob(ctx, storedb.UpdateImportJobParams{
			ID: row.ID, ExpectedRevision: row.Revision, Status: row.Status, Position: row.Position,
			Checkpoint: row.Checkpoint, MetadataJSON: row.MetadataJSON,
			NowMS: time.Now().Add(-uploadIdleTimeout - time.Minute).UnixMilli(),
		})
		return err
	}))
	must(t, s.expireUploads(ctx))
	expired := status(t, s, alice.ID, row.ID, StatusRemoved)
	if reason := JobFailureReason(expired); reason != "upload_incomplete" {
		t.Fatalf("failure reason = %q", reason)
	}
	if _, err := os.Stat(filepath.Join(s.dir, row.UploadPath.String)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired upload directory: %v", err)
	}
}

func TestReleaseUploadCleansFilesOfClearedImport(t *testing.T) {
	s, _, alice, _ := fixture(t, nil)
	ctx := t.Context()
	row, err := sendBatch(t, s, alice.ID, UploadTarget{Format: historyimport.Privacy, Files: 2, Bytes: 4}, "[]")
	must(t, err)
	dir, _, _, err := s.reserveUpload(ctx, alice.ID, UploadTarget{ImportID: row.ID, Offset: 1}, 0)
	must(t, err)
	_, err = s.Cleanup(ctx, alice.ID, row.ID)
	must(t, err)
	_, err = os.Stat(dir)
	must(t, err) // Cleanup leaves the files intact while the request owns them.
	s.releaseUpload(ctx, alice.ID)
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cleared upload remains after releasing the reservation: %v", err)
	}
}

func setWaiting(t *testing.T, s *Service, row storedb.ImportJob, reason historyimport.PauseReason, until time.Time) {
	t.Helper()
	ctx := t.Context()
	must(t, s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := tx.GetImportJob(ctx, row.ID)
		if err != nil {
			return err
		}
		meta, _ := jobMetadata(current)
		meta.PauseReason = reason
		_, err = update(ctx, tx, current, StatusWaiting, meta, sql.NullInt64{Int64: until.UnixMilli(), Valid: true})
		return err
	}))
}

func TestOwnerQueueKeepsOrderAndTakesTurns(t *testing.T) {
	s, _, alice, bob := fixture(t, nil)
	setCredentials(t, s.db, bob.ID, "synthetic-bob")
	ctx := t.Context()
	first := upload(t, s, alice.ID, historyimport.Privacy, "[]")
	second := upload(t, s, alice.ID, historyimport.Privacy, "[]")
	third := upload(t, s, alice.ID, historyimport.Privacy, "[]")

	// A Spotify wait on the owner's oldest import holds the ones behind it.
	setWaiting(t, s, first, historyimport.RateLimited, time.Now().Add(time.Hour))
	verifyIdle(t, s)
	// Pausing it lets the next import of the owner start.
	_, err := s.Pause(ctx, alice.ID, first.ID)
	must(t, err)
	runOne(t, s)
	status(t, s, alice.ID, second.ID, StatusDone)

	// Bob has not had a turn yet, so his newer import goes before Alice's.
	other := upload(t, s, bob.ID, historyimport.Privacy, "[]")
	runOne(t, s)
	status(t, s, bob.ID, other.ID, StatusDone)
	status(t, s, alice.ID, third.ID, StatusQueued)

	// A resumed import rejoins the queue at its original place.
	resumed, err := s.Retry(ctx, alice.ID, first.ID)
	must(t, err)
	if resumed.Status != StatusWaiting {
		t.Fatalf("resumed status = %q", resumed.Status)
	}
	verifyIdle(t, s)
	setWaiting(t, s, first, historyimport.RateLimited, time.Now().Add(-time.Second))
	runOne(t, s)
	status(t, s, alice.ID, first.ID, StatusDone)
	runOne(t, s)
	status(t, s, alice.ID, third.ID, StatusDone)
}

func TestOneOwnerRunsOneImportAtATime(t *testing.T) {
	s, _, alice, _ := fixture(t, nil)
	upload(t, s, alice.ID, historyimport.Privacy, "[]")
	upload(t, s, alice.ID, historyimport.Privacy, "[]")
	work, err := s.claimNext(t.Context())
	must(t, err)
	if work == nil {
		t.Fatal("no import was claimed")
	}
	verifyIdle(t, s)
	s.runClaim(t.Context(), *work)
	runOne(t, s)
}
