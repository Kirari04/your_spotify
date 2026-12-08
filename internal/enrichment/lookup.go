package enrichment

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	lookupBatch         = 50
	lookupQuickAttempts = 3
	lookupItemRetry     = idleInterval
	lookupItemLongRetry = 30 * 24 * time.Hour
	lookupProviderRetry = 30 * time.Minute
	maxProviderBackoff  = 4 // At most 16 times the base delay.
	lookupImportWait    = 5 * time.Second
	maxSlowdown         = 16 * spotify.DefaultMinDelay
)

type ISRCStatus struct {
	LookupState                                 string
	RetryAt                                     time.Time
	Slowdown                                    time.Duration
	Checked, Found, None, Remaining             int64
	ApplyCompletedAt                            time.Time
	Applying                                    bool
	TracksMerged, ListensRepointed, ISRCsStored int64
}

func (s *Service) ISRCLookupAvailable() bool {
	return s.spotify != nil
}

func (s *Service) ISRCStatus(ctx context.Context) (ISRCStatus, error) {
	queries := s.db.Read()
	job, err := queries.GetISRCEnrichmentJob(ctx)
	if err != nil {
		return ISRCStatus{}, err
	}
	progress, err := queries.GetISRCEnrichmentProgress(ctx)
	if err != nil {
		return ISRCStatus{}, err
	}
	return ISRCStatus{
		LookupState: job.LookupState, RetryAt: savedTime(job.RetryAtMS),
		Slowdown: time.Duration(job.SlowdownMS) * time.Millisecond,
		Checked:  progress.Found + progress.Missing, Found: progress.Found,
		None: progress.Missing, Remaining: progress.Remaining,
		ApplyCompletedAt: savedTime(job.ApplyCompletedAtMS),
		Applying:         job.Applying, TracksMerged: job.TracksMerged,
		ListensRepointed: job.ListensRepointed, ISRCsStored: job.IsrcsStored,
	}, nil
}

// StartISRC starts or resumes lookups using the given administrator's Spotify account.
func (s *Service) StartISRC(ctx context.Context, adminSpotifyID string) error {
	if s.spotify == nil {
		return ErrSpotifyUnavailable
	}
	return s.changeLookup(ctx, func(tx *storage.Tx) error {
		user, err := tx.GetUserBySpotifyID(ctx, adminSpotifyID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !user.Admin) {
			return ErrAdminRequired
		}
		if err != nil {
			return err
		}
		return tx.StartISRCEnrichmentLookup(ctx, sql.NullInt64{Int64: user.ID, Valid: true})
	})
}

func (s *Service) PauseISRC(ctx context.Context) error {
	return s.changeLookup(ctx, func(tx *storage.Tx) error {
		return tx.PauseISRCEnrichmentLookup(ctx)
	})
}

func (s *Service) changeLookup(ctx context.Context, change func(*storage.Tx) error) error {
	s.lookupMu.Lock()
	defer s.lookupMu.Unlock()
	if err := s.db.Write(ctx, change); err != nil {
		return err
	}
	if s.cancelLookup != nil {
		s.cancelLookup()
	}
	s.wake()
	return nil
}

func (s *Service) runISRC(ctx context.Context) {
	for ctx.Err() == nil {
		delay, err := s.stepISRC(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.logger.Warn("ISRC enrichment paused", "error", err)
			if delay <= 0 {
				delay = errorInterval
			}
		}
		if delay > 0 {
			wait(ctx, delay, s.wakeISRC)
		}
	}
}

func (s *Service) stepISRC(ctx context.Context) (time.Duration, error) {
	job, err := s.db.Read().GetISRCEnrichmentJob(ctx)
	if err != nil {
		return 0, err
	}
	if job.Applying {
		return 0, s.applyStep(ctx, job.ApplyAfterISRC)
	}
	switch job.LookupState {
	case "running", "budget", "rate-limited", "retry":
	default:
		return idleInterval, nil
	}
	if s.spotify == nil {
		return idleInterval, nil
	}
	if delay := time.Until(savedTime(job.RetryAtMS)); delay > 0 {
		if job.LookupState != "budget" {
			return delay, nil
		}
		// The retry time is when the allowance that paused the lookup regains
		// resume room. Recheck before then so a raised limit takes effect.
		resume, err := s.budgetAllowsResume(ctx, spotify.BudgetWindow(job.BudgetWindow))
		if err != nil {
			return 0, err
		}
		if !resume {
			return min(delay, budgetRecheckInterval), nil
		}
	}
	if !job.OwnerID.Valid {
		return 0, s.recordLookupState(ctx, job, "user-missing", time.Time{}, job.SlowdownMS)
	}
	user, err := s.db.Read().GetUser(ctx, job.OwnerID.Int64)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !user.Admin) {
		return 0, s.recordLookupState(ctx, job, "user-missing", time.Time{}, job.SlowdownMS)
	}
	if err != nil {
		return 0, err
	}
	if user.SpotifyReauthRequired {
		return 0, s.recordLookupState(ctx, job, "reauth", time.Time{}, job.SlowdownMS)
	}
	return s.lookupISRCBatch(ctx, job, user.SpotifyID)
}

func (s *Service) lookupISRCBatch(ctx context.Context, job storedb.ISRCEnrichmentJob, spotifyID string) (time.Duration, error) {
	tracks, err := s.db.Read().ListISRCEnrichmentUncheckedTracks(ctx, storedb.ListISRCEnrichmentUncheckedTracksParams{
		NowMS: optionalTime(time.Now()), BatchSize: lookupBatch,
	})
	if err != nil {
		return 0, err
	}
	if len(tracks) == 0 {
		if job.LookupState == "running" {
			return idleInterval, nil
		}
		return idleInterval, s.recordLookupState(ctx, job, "running", time.Time{}, job.SlowdownMS)
	}
	for _, track := range tracks {
		if s.importsActive != nil && s.importsActive() {
			return lookupImportWait, nil
		}
		attempt, done, err := s.prepareLookup(ctx, job, track.ID)
		if err != nil {
			return 0, err
		}
		if attempt == nil {
			return 0, nil
		}
		isrc, err := s.spotify.LookupISRC(attempt, spotifyID, track.SpotifyID, time.Duration(job.SlowdownMS)*time.Millisecond)
		cancelled := attempt.Err() != nil
		done()
		if cancelled {
			return 0, ctx.Err()
		}
		now := time.Now()
		result := storedb.RecordISRCEnrichmentLookupParams{TrackID: track.ID, FetchedAtMS: now.UnixMilli()}
		switch {
		case errors.Is(err, spotify.ErrISRCItem):
			result.Attempts = min(track.Attempts+1, lookupQuickAttempts)
			delay := lookupItemRetry
			if result.Attempts == lookupQuickAttempts {
				delay = lookupItemLongRetry
			}
			result.RetryAtMS = optionalTime(now.Add(delay))
			s.logger.Debug("ISRC lookup deferred", "track", track.SpotifyID, "error", err, "retry_in", delay)
		case err != nil:
			return s.lookupFailure(ctx, job, result, track.Attempts, err)
		default:
			isrc = spotify.NormalizeISRC(isrc)
			result.ISRC = sql.NullString{String: isrc, Valid: isrc != ""}
		}
		if err := s.recordLookupResult(ctx, job, result); err != nil {
			return 0, err
		}
	}
	return 0, nil
}

func (s *Service) recordLookupResult(ctx context.Context, job storedb.ISRCEnrichmentJob, result storedb.RecordISRCEnrichmentLookupParams) error {
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := tx.GetISRCEnrichmentJob(ctx)
		if err != nil || current.LookupRevision != job.LookupRevision {
			return err
		}
		unchecked, err := tx.IsISRCEnrichmentTrackUnchecked(ctx, result.TrackID)
		if err != nil || !unchecked {
			return err
		}
		if err := tx.RecordISRCEnrichmentLookup(ctx, result); err != nil {
			return err
		}
		if current.ProviderFailureStreak != 0 {
			if err := tx.SetISRCEnrichmentProviderRetry(ctx, storedb.SetISRCEnrichmentProviderRetryParams{
				ExpectedRevision: job.LookupRevision,
			}); err != nil {
				return err
			}
		}
		if current.LookupState == "running" {
			return nil
		}
		return tx.SetISRCEnrichmentLookupState(ctx, storedb.SetISRCEnrichmentLookupStateParams{
			LookupState: "running", SlowdownMS: job.SlowdownMS, ExpectedRevision: job.LookupRevision,
		})
	})
}

func (s *Service) prepareLookup(ctx context.Context, job storedb.ISRCEnrichmentJob, trackID int64) (context.Context, func(), error) {
	s.lookupMu.Lock()
	defer s.lookupMu.Unlock()
	queries := s.db.Read()
	current, err := queries.GetISRCEnrichmentJob(ctx)
	if err != nil || current.Applying || current.LookupRevision != job.LookupRevision || current.OwnerID != job.OwnerID {
		return nil, nil, err
	}
	unchecked, err := queries.IsISRCEnrichmentTrackUnchecked(ctx, trackID)
	if err != nil || !unchecked {
		return nil, nil, err
	}
	attempt, cancel := context.WithCancel(ctx)
	s.cancelLookup = cancel
	return attempt, func() {
		cancel()
		s.lookupMu.Lock()
		s.cancelLookup = nil
		s.lookupMu.Unlock()
	}, nil
}

// budgetAllowsResume applies the resume rule that import jobs use.
func (s *Service) budgetAllowsResume(ctx context.Context, window spotify.BudgetWindow) (bool, error) {
	now := time.Now().UTC()
	var records spotify.BudgetRecords
	err := s.db.ReadStats(ctx, func(q *storedb.Queries) error {
		var err error
		records, err = spotifydb.ReadBudgetRecords(ctx, q, now)
		return err
	})
	if err != nil {
		return false, err
	}
	return spotify.CalculateBudget(records, now).CanResume(window), nil
}

func (s *Service) recordLookupState(ctx context.Context, job storedb.ISRCEnrichmentJob, state string, retryAt time.Time, slowdown int64) error {
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		return tx.SetISRCEnrichmentLookupState(ctx, storedb.SetISRCEnrichmentLookupStateParams{
			LookupState: state, RetryAtMS: optionalTime(retryAt), SlowdownMS: slowdown,
			ExpectedRevision: job.LookupRevision,
		})
	})
}

func (s *Service) lookupFailure(ctx context.Context, job storedb.ISRCEnrichmentJob, result storedb.RecordISRCEnrichmentLookupParams, itemAttempts int64, failure error) (time.Duration, error) {
	var budget *spotify.BudgetExceededError
	var limited *spotify.RateLimitedError
	var response *spotify.HTTPError
	switch {
	case errors.As(failure, &budget):
		delay := min(max(time.Until(budget.Until), time.Second), budgetRecheckInterval)
		return delay, s.db.Write(ctx, func(tx *storage.Tx) error {
			return tx.SetISRCEnrichmentBudgetPause(ctx, storedb.SetISRCEnrichmentBudgetPauseParams{
				RetryAtMS: optionalTime(budget.Until), BudgetWindow: string(budget.Exhausted),
				ExpectedRevision: job.LookupRevision,
			})
		})
	case errors.As(failure, &limited):
		retry := limited.Until.Add(spotify.ResumeMargin)
		slowdown := min(job.SlowdownMS*3/2, maxSlowdown.Milliseconds())
		return max(time.Until(retry), time.Second), s.recordLookupState(ctx, job, "rate-limited", retry, slowdown)
	case errors.Is(failure, spotify.ErrReauthRequired):
		return 0, s.recordLookupState(ctx, job, "reauth", time.Time{}, job.SlowdownMS)
	case errors.As(failure, &response) && (response.StatusCode == http.StatusForbidden || response.StatusCode >= 500):
		delay, err := s.recordProviderFailure(ctx, job, result, itemAttempts)
		return delay, errors.Join(failure, err)
	default:
		err := s.recordLookupState(ctx, job, "retry", time.Now().Add(errorInterval), job.SlowdownMS)
		return errorInterval, errors.Join(failure, err)
	}
}

// Keep the job-wide cooldown for every provider failure. A repeated failure
// at the same track eventually moves it out of the way, without recording a miss
// or using up its retries for malformed track data.
func (s *Service) recordProviderFailure(ctx context.Context, job storedb.ISRCEnrichmentJob, result storedb.RecordISRCEnrichmentLookupParams, itemAttempts int64) (time.Duration, error) {
	now := time.UnixMilli(result.FetchedAtMS)
	delay := errorInterval
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := tx.GetISRCEnrichmentJob(ctx)
		if err != nil || current.LookupRevision != job.LookupRevision {
			return err
		}
		retry := storedb.SetISRCEnrichmentProviderRetryParams{
			TrackID:  sql.NullInt64{Int64: result.TrackID, Valid: true},
			Attempts: 1, ExpectedRevision: job.LookupRevision,
			FailureStreak: min(current.ProviderFailureStreak+1, lookupQuickAttempts+maxProviderBackoff),
		}
		delay <<= max(retry.FailureStreak-lookupQuickAttempts, 0)
		unchecked, err := tx.IsISRCEnrichmentTrackUnchecked(ctx, result.TrackID)
		if err != nil {
			return err
		}
		if unchecked {
			if current.ProviderRetryTrackID == retry.TrackID {
				retry.Attempts = current.ProviderRetryAttempts + 1
			}
			if retry.Attempts >= lookupQuickAttempts {
				result.Attempts = itemAttempts
				result.RetryAtMS = optionalTime(now.Add(lookupProviderRetry))
				if err := tx.RecordISRCEnrichmentLookup(ctx, result); err != nil {
					return err
				}
				retry.TrackID, retry.Attempts = sql.NullInt64{}, 0
			}
			if err := tx.SetISRCEnrichmentProviderRetry(ctx, retry); err != nil {
				return err
			}
		}
		return tx.SetISRCEnrichmentLookupState(ctx, storedb.SetISRCEnrichmentLookupStateParams{
			LookupState: "retry", RetryAtMS: optionalTime(now.Add(delay)),
			SlowdownMS: current.SlowdownMS, ExpectedRevision: job.LookupRevision,
		})
	})
	return delay, err
}
