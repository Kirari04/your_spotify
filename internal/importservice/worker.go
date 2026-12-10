package importservice

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const schedulerInterval = 2 * time.Second
const maxActiveClaims = 2
const maxAutoRetries = 5

type activeClaim struct {
	id     int64
	cancel context.CancelFunc
}

type claim struct {
	row      storedb.ImportJob
	job      historyimport.Job
	revision int64
	ctx      context.Context
}

// Run allows up to two distinct owners to work concurrently, one import per
// owner at a time. Both workers
// share the SQLite writer and the client's request queue with the poller.
func (s *Service) Run(ctx context.Context) error {
	if !s.running.CompareAndSwap(false, true) {
		return ErrConflict
	}
	defer s.running.Store(false)
	if err := s.recover(ctx); err != nil {
		return err
	}

	ticker := time.NewTicker(schedulerInterval)
	defer ticker.Stop()
	var workers sync.WaitGroup
	defer workers.Wait()
	var expired time.Time
	for ctx.Err() == nil {
		if time.Since(expired) >= time.Minute {
			if err := s.expireUploads(ctx); err != nil && ctx.Err() == nil {
				s.logger.Error("could not expire unfinished history uploads", "error", err)
			}
			expired = time.Now()
		}
		current, err := s.claimNext(ctx)
		if err != nil && ctx.Err() == nil {
			s.logger.Error("could not claim history import", "error", err)
		}
		if current != nil {
			workers.Go(func() { s.runClaim(ctx, *current) })
			continue
		}
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-ticker.C:
		}
	}
	return nil
}

func (s *Service) recover(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Read().ListImportJobsByStatus(ctx, StatusRunning)
	if err != nil {
		return err
	}
	for _, row := range rows {
		meta, managed := jobMetadata(row)
		if !managed {
			continue
		}
		meta.Claim = ""
		err := s.db.Write(ctx, func(tx *storage.Tx) error {
			if err := verifyClaimRow(ctx, tx, row); err != nil {
				return err
			}
			_, err := update(ctx, tx, row, StatusQueued, meta, sql.NullInt64{})
			return err
		})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	for _, status := range []string{StatusDone, StatusRemoved, StatusFailed} {
		rows, err := s.db.Read().ListImportJobsByStatus(ctx, status)
		if err != nil {
			return err
		}
		for _, row := range rows {
			meta, managed := jobMetadata(row)
			if !managed || (status == StatusFailed && !meta.Invalid) {
				continue
			}
			err := s.db.Write(ctx, func(tx *storage.Tx) error {
				if err := verifyClaimRow(ctx, tx, row); err != nil {
					return err
				}
				if status == StatusFailed {
					meta.FailureReason = "invalid_upload"
					if _, err := update(ctx, tx, row, StatusRemoved, meta, sql.NullInt64{}); err != nil {
						return err
					}
				}
				return clearStaging(ctx, tx, row.ID)
			})
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
	}
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	_, _, err = s.sweepUploads(ctx)
	return err
}

// claimNext keeps each owner's imports in submission order: only the owner's
// oldest queued or waiting import can start, so a wait for Spotify holds the
// imports behind it. Owners who started an import least recently go first.
func (s *Service) claimNext(ctx context.Context) (*claim, error) {
	// Keep queue selection and claim ordered with Pause and Retry.
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.active) >= maxActiveClaims {
		return nil, nil
	}

	now := time.Now().UTC()
	type head struct {
		row  storedb.ImportJob
		meta metadata
	}
	heads := make(map[int64]head)
	for _, status := range []string{StatusWaiting, StatusQueued} {
		rows, err := s.db.Read().ListImportJobsByStatus(ctx, status)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			meta, managed := jobMetadata(row)
			if current, seen := heads[row.UserID]; managed && (!seen || row.ID < current.row.ID) {
				heads[row.UserID] = head{row: row, meta: meta}
			}
		}
	}
	candidates := slices.Collect(maps.Values(heads))
	slices.SortFunc(candidates, func(a, b head) int {
		return cmp.Or(s.served[a.row.UserID].Compare(s.served[b.row.UserID]), cmp.Compare(a.row.ID, b.row.ID))
	})

	var budget *spotify.BudgetUsage
	for _, next := range candidates {
		row, meta := next.row, next.meta
		if row.RetryAtMS.Valid && row.RetryAtMS.Int64 > now.UnixMilli() {
			if meta.PauseReason != historyimport.BudgetExceeded || meta.BudgetLimit == 0 {
				continue
			}
			if budget == nil {
				records, err := s.usage.ReadBudget(ctx, now)
				if err != nil {
					return nil, err
				}
				usage := spotify.CalculateBudget(records, now)
				budget = &usage
			}
			if !resumeAfterBudgetChange(meta, *budget) {
				continue
			}
		}
		current, err := s.claimJob(ctx, row, meta)
		if err != nil || current != nil {
			return current, err
		}
	}
	return nil, nil
}

// expireUploads clears unfinished uploads that received no batch within
// uploadIdleTimeout, together with their files.
func (s *Service) expireUploads(ctx context.Context) error {
	rows, err := s.db.Read().ListImportJobsByStatus(ctx, StatusUploading)
	if err != nil {
		return err
	}
	cutoff := time.Now().Add(-uploadIdleTimeout).UnixMilli()
	for _, row := range rows {
		meta, managed := jobMetadata(row)
		if !managed || row.UpdatedAtMS > cutoff {
			continue
		}
		meta.FailureReason = "upload_incomplete"
		var expired storedb.ImportJob
		err := s.db.Write(ctx, func(tx *storage.Tx) error {
			if err := verifyClaimRow(ctx, tx, row); err != nil {
				return err
			}
			expired, err = update(ctx, tx, row, StatusRemoved, meta, sql.NullInt64{})
			return err
		})
		if errors.Is(err, sql.ErrNoRows) {
			continue // A batch arrived or the owner cleared it.
		}
		if err != nil {
			return err
		}
		s.cleanupTerminal(ctx, expired)
	}
	return nil
}

// resumeAfterBudgetChange lets a budget-paused job resume before its retry
// time once the allowance that paused it has resume room again, for example
// after an administrator raised that limit. Allowances that did not pause the
// job only need to have room.
func resumeAfterBudgetChange(meta metadata, usage spotify.BudgetUsage) bool {
	return usage.CanResume(spotify.BudgetWindow(meta.BudgetWindow))
}

func (s *Service) claimJob(ctx context.Context, row storedb.ImportJob, meta metadata) (*claim, error) {
	if s.active[row.UserID].id != 0 {
		return nil, nil
	}

	user, err := s.db.Read().GetUser(ctx, row.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	credentials, err := s.db.Read().GetSpotifyAccountCredentials(ctx, user.SpotifyID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if meta.PauseReason == historyimport.ReauthRequired &&
		(credentials.SpotifyReauthRequired || credentials.Revision == meta.ReauthRevision ||
			(credentials.AccessToken.String == "" && credentials.RefreshToken.String == "")) {
		return nil, nil
	}

	meta = metadata{
		Files: meta.Files, Expected: meta.Expected, Bytes: meta.Bytes, UploadKey: meta.UploadKey,
		FileSizes: meta.FileSizes, Claim: rand.Text(), Attempts: meta.Attempts,
	}
	var claimed storedb.ImportJob
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		if err := verifyClaimRow(ctx, tx, row); err != nil {
			return err
		}
		claimed, err = update(ctx, tx, row, StatusRunning, meta, sql.NullInt64{})
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil // Updated or removed since the scheduler read the row.
	}
	if err != nil {
		return nil, err
	}
	work, cancel := context.WithCancel(ctx)
	s.active[row.UserID] = activeClaim{id: row.ID, cancel: cancel}
	s.served[row.UserID] = time.Now()
	s.uploadMu.Lock()
	s.reading[row.UploadPath.String] = true
	s.uploadMu.Unlock()
	return &claim{
		row: claimed, ctx: work, revision: credentials.Revision,
		job: historyimport.Job{
			ID: strconv.FormatInt(row.ID, 10), UserID: user.SpotifyID,
			Format: historyimport.Format(row.Kind), Claim: meta.Claim,
		},
	}, nil
}

func verifyClaimRow(ctx context.Context, tx *storage.Tx, row storedb.ImportJob) error {
	current, err := tx.GetImportJob(ctx, row.ID)
	if err != nil {
		return err
	}
	// SQLite can reuse a deleted job ID after an account is removed.
	if current.UserID != row.UserID || current.UploadPath != row.UploadPath || current.Revision != row.Revision {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Service) runClaim(ctx context.Context, current claim) {
	defer s.releaseClaim(current)
	runErr := s.runEngine(current)
	s.uploadMu.Lock()
	delete(s.reading, current.row.UploadPath.String)
	s.uploadMu.Unlock()
	for {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_, err := s.finish(saveCtx, current, runErr)
		if err == nil {
			// A paused worker can have been removed while it was draining.
			// The fresh upload reference check also covers that case.
			s.cleanupTerminal(saveCtx, current.row)
			cancel()
			return
		}
		cancel()
		s.logger.Error("could not save history import status", "job", current.row.ID, "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(schedulerInterval):
		}
	}
}

func (s *Service) releaseClaim(current claim) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active[current.row.UserID].cancel()
	delete(s.active, current.row.UserID)
	s.notify()
}

func (s *Service) runEngine(current claim) error {
	meta, _ := jobMetadata(current.row)
	paths := make([]string, meta.Files)
	for i := range paths {
		paths[i] = uploadName(i)
	}

	// Extended imports with retained plans and completed checkpoints can
	// finish even if an upload disappeared. Let the engine classify missing
	// files only if this run still needs them.
	root, err := os.OpenRoot(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return s.engine.Run(current.ctx, current.job, nil, paths)
	}
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := root.OpenRoot(current.row.UploadPath.String)
	if errors.Is(err, fs.ErrNotExist) {
		return s.engine.Run(current.ctx, current.job, nil, paths)
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	return s.engine.Run(current.ctx, current.job, dir.FS(), paths)
}

func (s *Service) finish(ctx context.Context, current claim, runErr error) (storedb.ImportJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	status := StatusDone
	meta, _ := jobMetadata(current.row)
	meta.Claim = ""
	var retry sql.NullInt64
	switch pause, paused := errors.AsType[*historyimport.Pause](runErr); {
	case runErr == nil:
	case current.ctx.Err() != nil:
		status = StatusQueued
	case paused:
		status = StatusWaiting
		meta.PauseReason = pause.Reason
		if budget, ok := errors.AsType[*spotify.BudgetExceededError](pause); ok {
			meta.BudgetLimit = budget.Budget
			meta.BudgetWindow = string(budget.Exhausted)
		}
		if pause.Reason == historyimport.ReauthRequired {
			meta.ReauthRevision = current.revision
		} else {
			retry = sql.NullInt64{
				Int64: max(pause.Until.UnixMilli(), time.Now().Add(schedulerInterval).UnixMilli()),
				Valid: true,
			}
		}
	case errors.Is(runErr, historyimport.ErrPlanningLimit):
		status = StatusRemoved
		meta.FailureReason = "planning_limit"
	case errors.Is(runErr, historyimport.ErrInvalidImport):
		status = StatusRemoved
		meta.Invalid = true
		meta.FailureReason = "invalid_upload"
	case retryable(runErr):
		status = StatusWaiting
		meta.PauseReason = historyimport.TemporaryFailure
	case errors.Is(runErr, errSpotifyRequest), errors.Is(runErr, historyimport.ErrSearchRejected):
		status = StatusFailed
		meta.FailureReason = "spotify_request"
	default:
		status = StatusFailed
		meta.FailureReason = "storage_failure"
	}

	var updated storedb.ImportJob
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		row, err := tx.GetImportJob(ctx, current.row.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// The engine may have advanced the revision and checkpoint. A user
		// action during this claim owns the scheduler status.
		active, _ := jobMetadata(row)
		if row.Status != StatusRunning || row.UserID != current.row.UserID || active.Claim != current.job.Claim {
			return nil
		}
		if row.Checkpoint != current.row.Checkpoint {
			meta.Attempts = 0
		}
		if meta.PauseReason == historyimport.TemporaryFailure {
			if meta.Attempts >= maxAutoRetries {
				status = StatusFailed
				meta.PauseReason = ""
				meta.FailureReason = "temporary_failure"
			} else {
				delay := 5 * time.Second << meta.Attempts
				retry = sql.NullInt64{Int64: time.Now().Add(delay).UnixMilli(), Valid: true}
				meta.Attempts++
			}
		}
		updated, err = update(ctx, tx, row, status, meta, retry)
		if err != nil || (status != StatusDone && status != StatusRemoved) {
			return err
		}
		if status == StatusDone {
			if err := recordHistoryReady(ctx, tx, row); err != nil {
				return err
			}
		}
		return clearStaging(ctx, tx, row.ID)
	})
	if err != nil {
		return storedb.ImportJob{}, err
	}
	if updated.Status == StatusFailed || updated.Status == StatusRemoved {
		// Engine errors can contain uploaded text or request URLs.
		s.logger.Warn("history import failed", "job", updated.ID, "reason", meta.FailureReason)
	}
	return updated, nil
}

func retryable(err error) bool {
	if errors.Is(err, historyimport.ErrTemporary) {
		return true
	}
	if sqliteErr, ok := errors.AsType[*sqlite.Error](err); ok {
		switch sqliteErr.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED, sqlite3.SQLITE_IOERR:
			return true
		}
	}
	return false
}

func (s *Service) cleanupTerminal(ctx context.Context, row storedb.ImportJob) {
	if err := s.removeUnreferencedUpload(ctx, row.UploadPath.String); err != nil {
		s.logger.Error("could not remove retained history upload", "job", row.ID, "error", err)
	}
}

// recordHistoryReady starts the account's post-import welcome when this is
// the first finished import whose plays are visible now. Plays removed or
// hidden while the import ran do not count. Imports that only found
// duplicates or nothing to add leave the account eligible.
func recordHistoryReady(ctx context.Context, tx *storage.Tx, row storedb.ImportJob) error {
	result, err := tx.GetImportJobVisibleListens(ctx, row.ID)
	if err != nil || result.Added == 0 {
		return err
	}
	_, err = tx.MarkHistoryReady(ctx, storedb.MarkHistoryReadyParams{
		UserID: row.UserID, Added: sql.NullInt64{Int64: result.Added, Valid: true},
		OldestMS: sql.NullInt64{Int64: result.OldestMS, Valid: true}, AtMS: sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true},
	})
	return err
}
