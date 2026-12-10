package application

import (
	"context"
	"log/slog"
	"time"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
)

const spotifyHistoryRetention = 91 * 24 * time.Hour

func pruneExpiredState(ctx context.Context, db *storage.Store, logger *slog.Logger) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for ctx.Err() == nil {
		now := time.Now()
		expired := now.Add(-spotifyHistoryRetention).UnixMilli()
		deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := db.Write(deadline, func(tx *storage.Tx) error {
			if _, err := tx.DeleteExpiredSessions(deadline, now.UnixMilli()); err != nil {
				return err
			}
			if _, err := tx.DeleteExpiredPasswordResetTokens(deadline, now.UnixMilli()); err != nil {
				return err
			}
			if err := tx.DeleteExpiredSpotifyBlock(deadline, now.UnixMilli()); err != nil {
				return err
			}
			if _, err := tx.DeleteSpotifyUsageBefore(deadline, expired); err != nil {
				return err
			}
			// Recent buckets only count toward the rolling hour. Keep a margin
			// for clock adjustments.
			recent := spotify.RecentCutoff(now).Add(-time.Hour).UnixMilli()
			if _, err := tx.DeleteSpotifyRecentRequestsBefore(deadline, recent); err != nil {
				return err
			}
			_, err := tx.DeleteSpotifyLimitEventsBefore(deadline, expired)
			return err
		})
		cancel()
		if err != nil && ctx.Err() == nil {
			logger.WarnContext(ctx, "could not prune expired application state", "error", err)
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}
