package importservice

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const schedulerInterval = 2 * time.Second

type claim struct {
	row      storedb.ImportJob
	job      historyimport.Job
	revision int64
	ctx      context.Context
}

// Run schedules one import at a time for the single application process that
// owns the data directory. It recovers its previous claims on startup and
// returns after active import work stops on cancellation.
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
	for ctx.Err() == nil {
		current, err := s.claimNext(ctx)
		switch {
		case err != nil:
			if ctx.Err() == nil {
				s.logger.Error("could not claim history import", "error", err)
			}
		case current != nil:
			s.runClaim(ctx, *current)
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
	for _, status := range []string{StatusDone, StatusRemoved} {
		rows, err := s.db.Read().ListImportJobsByStatus(ctx, status)
		if err != nil {
			return err
		}
		for _, row := range rows {
			s.cleanupTerminal(row)
		}
	}
	return nil
}

func (s *Service) claimNext(ctx context.Context) (*claim, error) {
	now := time.Now().UTC()
	var budget *spotify.BudgetUsage
	for _, status := range []string{StatusWaiting, StatusQueued} {
		rows, err := s.db.Read().ListImportJobsByStatus(ctx, status)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			meta, managed := jobMetadata(row)
			if !managed {
				continue
			}
			if row.RetryAtMS.Valid && row.RetryAtMS.Int64 > now.UnixMilli() {
				if meta.PauseReason != historyimport.BudgetExceeded || meta.BudgetLimit == 0 {
					continue
				}
				if budget == nil {
					hour := now.Truncate(time.Hour)
					limit, hours, err := s.usage.ReadBudget(ctx, hour.Add(-24*time.Hour), hour)
					if err != nil {
						return nil, err
					}
					usage := spotify.CalculateBudget(hours, now, limit)
					budget = &usage
				}
				if budget.Budget <= meta.BudgetLimit || budget.Used > max(0, budget.Budget-spotify.BudgetResumeRoom) {
					continue
				}
			}
			current, err := s.claimJob(ctx, row, meta)
			if err != nil || current != nil {
				return current, err
			}
		}
	}
	return nil, nil
}

func (s *Service) claimJob(ctx context.Context, row storedb.ImportJob, meta metadata) (*claim, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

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

	meta = metadata{Files: meta.Files}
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
	s.active, s.cancel = row.ID, cancel
	return &claim{
		row: claimed, ctx: work, revision: credentials.Revision,
		job: historyimport.Job{ID: strconv.FormatInt(row.ID, 10), UserID: user.SpotifyID, Format: historyimport.Format(row.Kind)},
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
	runErr := s.runEngine(current)
	for {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		row, err := s.finish(saveCtx, current, runErr)
		cancel()
		if err == nil {
			if row.Status == StatusDone {
				s.cleanupTerminal(row)
			}
			return
		}
		s.logger.Error("could not save history import status", "job", current.row.ID, "error", err)
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.cancel()
			s.active, s.cancel = 0, nil
			s.mu.Unlock()
			return
		case <-time.After(schedulerInterval):
		}
	}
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
	var retry sql.NullInt64
	switch pause, paused := errors.AsType[*historyimport.Pause](runErr); {
	case runErr == nil:
	case paused:
		status = StatusWaiting
		meta.PauseReason = pause.Reason
		if budget, ok := errors.AsType[*spotify.BudgetExceededError](pause); ok {
			meta.BudgetLimit = budget.Budget
		}
		if pause.Reason == historyimport.ReauthRequired {
			meta.ReauthRevision = current.revision
		} else {
			retry = sql.NullInt64{
				Int64: max(pause.Until.UnixMilli(), time.Now().Add(schedulerInterval).UnixMilli()),
				Valid: true,
			}
		}
	case current.ctx.Err() != nil:
		status = StatusQueued
	default:
		status = StatusFailed
		meta.Invalid = errors.Is(runErr, historyimport.ErrInvalidImport)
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
		if row.Status != StatusRunning || row.UserID != current.row.UserID || row.UploadPath != current.row.UploadPath {
			return nil
		}
		updated, err = update(ctx, tx, row, status, meta, retry)
		return err
	})
	if err != nil {
		return storedb.ImportJob{}, err
	}
	s.cancel()
	s.active, s.cancel = 0, nil
	if updated.Status == StatusFailed {
		// Engine errors can contain uploaded text or request URLs.
		s.logger.Warn("history import failed", "job", updated.ID, "invalid_input", meta.Invalid)
	}
	return updated, nil
}

func (s *Service) cleanupTerminal(row storedb.ImportJob) {
	if err := s.removeUpload(row); err != nil {
		s.logger.Error("could not remove retained history upload", "job", row.ID, "error", err)
	}
}
