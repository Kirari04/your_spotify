package spotifydb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	// An hour between completed checks stands out from regular polling, including idle accounts.
	trackingInterruptionThreshold = time.Hour
	// Each account keeps its most recent interruptions. Pruning moves the
	// start of the complete history past the newest removed interruption.
	trackingHistoryLimit = 50

	trackingCauseAuthorization = "authorization"
	trackingCauseCollection    = "collection"
)

// trackingGapStart returns where a new interruption begins. An interruption
// cannot begin before the previous one ended, and a failure after an hour
// without a completed check begins at that check.
func trackingGapStart(at int64, lastChecked, previousEnd sql.NullInt64) int64 {
	start := at
	if lastChecked.Valid && lastChecked.Int64 <= at-trackingInterruptionThreshold.Milliseconds() {
		start = lastChecked.Int64
	}
	if previousEnd.Valid && previousEnd.Int64 > start {
		start = min(previousEnd.Int64, at)
	}
	return start
}

func latestTrackingInterruption(ctx context.Context, tx *storage.Tx, userID int64) (storedb.SpotifyTrackingInterruption, bool, error) {
	row, err := tx.LatestSpotifyTrackingInterruption(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return row, false, nil
	}
	return row, err == nil, err
}

func trackingRow(ctx context.Context, tx *storage.Tx, userID int64) (storedb.SpotifyTracking, error) {
	row, err := tx.GetSpotifyTracking(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return row, nil
	}
	return row, err
}

// startAuthorizationInterruption opens an interruption when Spotify rejects
// the account's authorization, or records a newer rejection on an open interruption.
func startAuthorizationInterruption(ctx context.Context, tx *storage.Tx, userID int64, at time.Time) error {
	latest, found, err := latestTrackingInterruption(ctx, tx, userID)
	if err != nil {
		return err
	}
	status, err := trackingRow(ctx, tx, userID)
	if err != nil {
		return err
	}
	if !found || latest.EndedAtMS.Valid {
		start := trackingGapStart(at.UnixMilli(), status.LastCheckedAtMS, latest.EndedAtMS)
		if err := addTrackingInterruption(ctx, tx, userID, trackingCauseAuthorization, start, sql.NullInt64{}); err != nil {
			return err
		}
	}
	rejectedAt := at.UnixMilli()
	if status.LastRejectedAtMS.Valid {
		rejectedAt = max(rejectedAt, status.LastRejectedAtMS.Int64)
	}
	return tx.RecordSpotifyTrackingRejection(ctx, storedb.RecordSpotifyTrackingRejectionParams{
		UserID: userID, LastRejectedAtMS: sql.NullInt64{Int64: rejectedAt, Valid: true},
	})
}

// recordTrackingCheck closes an open interruption, or records a gap when an
// hour or more passed since the previous completed check.
func recordTrackingCheck(ctx context.Context, tx *storage.Tx, userID int64, startedAt, checkedAt time.Time) error {
	status, err := trackingRow(ctx, tx, userID)
	if err != nil {
		return err
	}
	checked := checkedAt.UnixMilli()
	if status.LastCheckedAtMS.Valid && status.LastCheckedAtMS.Int64 > checked {
		return nil
	}
	latest, found, err := latestTrackingInterruption(ctx, tx, userID)
	if err != nil {
		return err
	}
	open := found && !latest.EndedAtMS.Valid
	if open {
		// The displayed interval can start at the last successful check,
		// well before the rejection that superseded this in-flight check.
		rejectedAt := latest.StartedAtMS
		if status.LastRejectedAtMS.Valid {
			rejectedAt = status.LastRejectedAtMS.Int64
		}
		if rejectedAt >= startedAt.UnixMilli() {
			return nil
		}
	}
	if status.UserID == 0 {
		if err := tx.EnsureSpotifyTracking(ctx, storedb.EnsureSpotifyTrackingParams{UserID: userID, RecordedSinceMS: checked}); err != nil {
			return err
		}
	}
	switch {
	case open:
		err = tx.EndSpotifyTrackingInterruption(ctx, storedb.EndSpotifyTrackingInterruptionParams{
			ID: latest.ID, EndedAtMS: sql.NullInt64{Int64: max(checked, latest.StartedAtMS), Valid: true},
		})
	case status.LastCheckedAtMS.Valid && status.LastCheckedAtMS.Int64 <= checked-trackingInterruptionThreshold.Milliseconds():
		start := trackingGapStart(checked, status.LastCheckedAtMS, latest.EndedAtMS)
		err = addTrackingInterruption(ctx, tx, userID, trackingCauseCollection, start, sql.NullInt64{Int64: checked, Valid: true})
	}
	if err != nil {
		return err
	}
	return tx.SetSpotifyTrackingCheck(ctx, storedb.SetSpotifyTrackingCheckParams{
		UserID: userID, LastCheckedAtMS: sql.NullInt64{Int64: checked, Valid: true},
	})
}

func addTrackingInterruption(ctx context.Context, tx *storage.Tx, userID int64, cause string, start int64, end sql.NullInt64) error {
	if err := tx.EnsureSpotifyTracking(ctx, storedb.EnsureSpotifyTrackingParams{UserID: userID, RecordedSinceMS: start}); err != nil {
		return err
	}
	if err := tx.InsertSpotifyTrackingInterruption(ctx, storedb.InsertSpotifyTrackingInterruptionParams{
		UserID: userID, Cause: cause, StartedAtMS: start, EndedAtMS: end,
	}); err != nil {
		return err
	}
	if err := tx.CountSpotifyTrackingInterruption(ctx, userID); err != nil {
		return err
	}
	return pruneTrackingHistory(ctx, tx, userID)
}

func pruneTrackingHistory(ctx context.Context, tx *storage.Tx, userID int64) error {
	boundary, err := tx.PrunedSpotifyTrackingBoundary(ctx, storedb.PrunedSpotifyTrackingBoundaryParams{
		UserID: userID, Keep: trackingHistoryLimit,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := tx.PruneSpotifyTrackingInterruptions(ctx, storedb.PruneSpotifyTrackingInterruptionsParams{
		UserID: userID, Keep: trackingHistoryLimit,
	}); err != nil {
		return err
	}
	return tx.AdvanceSpotifyTrackingHistory(ctx, storedb.AdvanceSpotifyTrackingHistoryParams{
		UserID: userID, RecordedSinceMS: boundary,
	})
}
