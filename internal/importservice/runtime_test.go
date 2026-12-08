package importservice

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/importdb"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type gatedUpload struct {
	io.ReadCloser
	first sync.Once
	wait  func()
}

func (b *gatedUpload) Read(p []byte) (int, error) {
	b.first.Do(b.wait)
	return b.ReadCloser.Read(p)
}

func TestUploadReservationsProtectInFlightAndRetainedFiles(t *testing.T) {
	s, _, alice, bob := fixture(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req := uploadRequest(t, "imports", "[]")
	s.limits = uploadLimits{concurrent: 1, directories: 1, bytes: req.ContentLength + 1}
	entered, release := make(chan struct{}), make(chan struct{})
	req.Body = &gatedUpload{ReadCloser: req.Body, wait: func() {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
	}}
	type uploaded struct {
		row storedb.ImportJob
		err error
	}
	done := make(chan uploaded, 1)
	go func() {
		row, err := s.Upload(ctx, alice.ID, UploadTarget{Format: historyimport.Privacy}, req)
		done <- uploaded{row: row, err: err}
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("upload did not open its body")
	}
	orphan := filepath.Join(s.dir, uploadPrefix+rand.Text())
	must(t, os.Mkdir(orphan, 0700))
	must(t, s.recover(ctx))
	if _, err := os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan directory after startup sweep: %v", err)
	}
	tryBob := func(want error) {
		t.Helper()
		_, err := s.Upload(ctx, bob.ID, UploadTarget{Format: historyimport.Privacy}, uploadRequest(t, "imports", "[]"))
		if !errors.Is(err, want) {
			t.Fatalf("second upload returned %v, want %v", err, want)
		}
	}
	tryBob(ErrUploadBusy)
	s.limits.concurrent, s.limits.directories = 2, 2
	tryBob(ErrUploadCapacity) // The first body still owns its entire reservation.
	close(release)
	result := <-done
	must(t, result.err)
	must(t, s.recover(ctx))
	if _, err := os.Stat(filepath.Join(s.dir, result.row.UploadPath.String, "01.json")); err != nil {
		t.Fatalf("startup sweep removed a referenced upload: %v", err)
	}
	s.limits.bytes = 1 << 20
	s.limits.directories = 1
	tryBob(ErrUploadCapacity)
	_, err := s.Pause(ctx, alice.ID, result.row.ID)
	must(t, err)
	_, err = s.Cleanup(ctx, alice.ID, result.row.ID)
	must(t, err)
	tryBob(nil)
}

func TestManagedClaimFencesStagingAndCheckpoints(t *testing.T) {
	s, _, alice, _ := fixture(t, nil)
	ctx := t.Context()
	row := upload(t, s, alice.ID, historyimport.Extended, "[]")
	first, err := s.claimNext(ctx)
	must(t, err)
	if first == nil {
		t.Fatal("no import was claimed")
	}
	adapter := s.store.(*importdb.Store)
	batch := historyimport.Batch{After: historyimport.Checkpoint{Validated: true, TotalRows: 2, NextRow: 1}}
	must(t, adapter.Commit(ctx, first.job, batch))
	if rows := adapter.ProcessedRows(); rows != 1 {
		t.Fatalf("committed counter = %d, want 1", rows)
	}
	must(t, adapter.SaveResolution(ctx, first.job, historyimport.Lookup{ID: "sample"}, historyimport.Resolution{}))
	must(t, adapter.StageCatalog(ctx, first.job, spotify.Track{ID: "sample"}, nil))
	_, err = s.Pause(ctx, alice.ID, row.ID)
	must(t, err)

	nextBatch := historyimport.Batch{Before: batch.After, After: historyimport.Checkpoint{Validated: true, TotalRows: 2, NextRow: 2}}
	rejectStale := func(job historyimport.Job) {
		t.Helper()
		_, planErr := adapter.SavePlan(ctx, job, historyimport.Plan{})
		for _, err := range []error{
			planErr,
			adapter.Commit(ctx, job, nextBatch),
			adapter.SaveResolution(ctx, job, historyimport.Lookup{ID: "late"}, historyimport.Resolution{}),
			adapter.StageCatalog(ctx, job, spotify.Track{ID: "late"}, nil),
		} {
			if !errors.Is(err, historyimport.ErrClaimLost) {
				t.Fatalf("stale worker could write: %v", err)
			}
		}
	}
	// Use a live context to prove the database fence independently of cancel.
	rejectStale(first.job)
	s.runClaim(ctx, *first)
	_, err = s.Retry(ctx, alice.ID, row.ID)
	must(t, err)
	next, err := s.claimNext(ctx)
	must(t, err)
	if next == nil {
		t.Fatal("no replacement claim")
	}
	rejectStale(first.job)
	rejectStale(importdb.Job(row, alice.SpotifyID))
	must(t, adapter.Commit(ctx, next.job, nextBatch))
	_, err = adapter.SavePlan(ctx, next.job, historyimport.Plan{TotalRows: 2})
	must(t, err)
	_, err = s.Pause(ctx, alice.ID, row.ID)
	must(t, err)
	_, err = s.Cleanup(ctx, alice.ID, row.ID)
	must(t, err)
	s.runClaim(ctx, *next)
	status(t, s, alice.ID, row.ID, StatusRemoved)

	read := s.db.Read()
	_, planErr := read.GetHistoryImportPlanPart(ctx, storedb.GetHistoryImportPlanPartParams{JobID: row.ID})
	_, lookupErr := read.GetHistoryImportResolution(ctx, storedb.GetHistoryImportResolutionParams{JobID: row.ID, TrackID: "sample"})
	_, catalogErr := read.GetHistoryImportStagedCatalog(ctx, storedb.GetHistoryImportStagedCatalogParams{JobID: row.ID, TrackID: "sample"})
	for _, err := range []error{planErr, lookupErr, catalogErr} {
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("removed job retained staging: %v", err)
		}
	}
	if rows := adapter.ProcessedRows(); rows != 2 {
		t.Fatalf("stale batches affected the counter: %d", rows)
	}
}

func TestTransientFailureBackoffSurvivesRestartAndStops(t *testing.T) {
	s, client, alice, _ := fixture(t, func(*http.Request) (*http.Response, error) {
		return response(http.StatusServiceUnavailable, "synthetic"), nil
	})
	row := upload(t, s, alice.ID, historyimport.Privacy, privacyPlay)
	for step := range maxAutoRetries {
		soon := time.Now().Add((5 * time.Second) << step)
		runOne(t, s)
		waiting := status(t, s, alice.ID, row.ID, StatusWaiting)
		if JobPauseReason(waiting) != historyimport.TemporaryFailure || !waiting.RetryAtMS.Valid ||
			waiting.RetryAtMS.Int64 < soon.UnixMilli() {
			t.Fatalf("attempt %d has unexpected backoff: %+v", step, waiting)
		}
		restarted := service(t, s.db, client, filepath.Dir(s.dir))
		must(t, restarted.recover(t.Context()))
		verifyIdle(t, restarted)
		s = restarted
		must(t, s.db.Write(t.Context(), func(tx *storage.Tx) error {
			meta, _ := jobMetadata(waiting)
			_, err := update(t.Context(), tx, waiting, StatusWaiting, meta, sql.NullInt64{Int64: 1, Valid: true})
			return err
		}))
	}
	runOne(t, s)
	failed := status(t, s, alice.ID, row.ID, StatusFailed)
	if JobFailureReason(failed) != "temporary_failure" || failed.RetryAtMS.Valid {
		t.Fatalf("unexpected exhaustion state: %+v", failed)
	}
	verifyIdle(t, s)
	_, err := s.Retry(t.Context(), alice.ID, row.ID)
	must(t, err)
	runOne(t, s)
	status(t, s, alice.ID, row.ID, StatusWaiting)
}

func TestSearchRejectionCanTryFallbackButCannotBecomeAMiss(t *testing.T) {
	var terms []string
	s, _, alice, _ := fixture(t, func(req *http.Request) (*http.Response, error) {
		terms = append(terms, req.URL.Query().Get("q"))
		return response(http.StatusBadRequest, "private text"), nil
	})
	row := upload(t, s, alice.ID, historyimport.Privacy, `[{"endTime":"2024-01-02 12:45","artistName":"First","trackName":"A & B (Live)","msPlayed":40000}]`)
	runOne(t, s)
	failed := status(t, s, alice.ID, row.ID, StatusFailed)
	if len(terms) != 2 || terms[0] != "track:A & B (Live) artist:First" || terms[1] != "track:A & B artist:First" {
		t.Fatalf("Spotify searches = %q", terms)
	}
	if JobFailureReason(failed) != "spotify_request" || failed.Position != 0 {
		t.Fatalf("rejected searches advanced the checkpoint: %+v", failed)
	}
}

func TestTwoImportOwnersAndPollerMakeProgressTogether(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var firstSearch sync.Once
	s, client, alice, bob := fixture(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/v1/search":
			firstSearch.Do(func() {
				close(entered)
				select {
				case <-release:
				case <-req.Context().Done():
				}
			})
			return response(http.StatusOK, `{"tracks":{"items":[`+track+`]}}`), nil
		case "/v1/me/player/recently-played":
			return response(http.StatusOK, `{"items":[{"played_at":"2025-01-02T12:45:00Z","track":`+track+`}]}`), nil
		case "/v1/artists/first", "/v1/artists/second":
			return response(http.StatusNotFound, "{}"), nil
		default:
			return nil, errors.New("unexpected synthetic Spotify request")
		}
	})
	setCredentials(t, s.db, bob.ID, "synthetic-bob")
	var carol storedb.User
	must(t, s.db.Write(t.Context(), func(tx *storage.Tx) error {
		var err error
		carol, err = tx.CreateUser(t.Context(), storedb.CreateUserParams{SpotifyID: "carol"})
		return err
	}))
	setCredentials(t, s.db, carol.ID, "synthetic-carol")
	first := upload(t, s, alice.ID, historyimport.Privacy, privacyPlay)
	second := upload(t, s, bob.ID, historyimport.Privacy, privacyPlay)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	stopped := make(chan error, 1)
	go func() { stopped <- s.Run(ctx) }()
	var poll sync.WaitGroup
	defer func() {
		cancel()
		must(t, <-stopped)
		poll.Wait()
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("neither import reached Spotify")
	}
	await(t, ctx, func() bool {
		one, err := s.GetJob(ctx, alice.ID, first.ID)
		must(t, err)
		two, err := s.GetJob(ctx, bob.ID, second.ID)
		must(t, err)
		return one.Status == StatusRunning && two.Status == StatusRunning
	})
	if !s.HasActiveClaims() {
		t.Fatal("running imports should cause enrichment lookups to yield")
	}
	browse, err := s.db.ListHistory(ctx, storage.HistoryQuery{UserID: carol.ID})
	must(t, err)
	if len(browse.Listens) != 0 {
		t.Fatal("account without plays saw another owner's history")
	}
	must(t, s.db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.RenameAccount(ctx, storedb.RenameAccountParams{ID: carol.ID, DisplayName: "Third listener"})
		return err
	}))
	poll.Go(func() {
		_ = spotify.NewPoller(client, spotifydb.New(s.db), false, nil).Run(ctx)
	})
	close(release)
	await(t, ctx, func() bool {
		for _, owner := range []int64{alice.ID, bob.ID} {
			listens, err := s.db.Read().ListHistoryImportPlanningListens(ctx, storedb.ListHistoryImportPlanningListensParams{
				UserID: owner, LastMS: math.MaxInt64, PageSize: 10,
			})
			must(t, err)
			if len(listens) != 2 {
				return false
			}
		}
		page, err := s.db.ListHistory(ctx, storage.HistoryQuery{UserID: carol.ID})
		must(t, err)
		return len(page.Listens) == 1
	})
	await(t, ctx, func() bool {
		one, err := s.GetJob(ctx, alice.ID, first.ID)
		must(t, err)
		two, err := s.GetJob(ctx, bob.ID, second.ID)
		must(t, err)
		return one.Status == StatusDone && two.Status == StatusDone && !s.HasActiveClaims()
	})
	checkpoint, err := s.db.Checkpoint(ctx)
	must(t, err)
	if checkpoint.Busy || checkpoint.LogFrames != checkpoint.CheckpointedFrames || s.db.BusyWrites() != 0 {
		t.Fatalf("SQLite still busy after overlapping imports: %+v", checkpoint)
	}
}

func await(t *testing.T, ctx context.Context, condition func() bool) {
	t.Helper()
	ticks := time.NewTicker(5 * time.Millisecond)
	defer ticks.Stop()
	for !condition() {
		select {
		case <-ctx.Done():
			t.Fatal("condition was not met before deadline")
		case <-ticks.C:
		}
	}
}
