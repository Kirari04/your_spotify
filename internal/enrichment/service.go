// Package enrichment runs the instance-wide ISRC and MusicBrainz jobs.
package enrichment

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage"
)

const (
	idleInterval  = 10 * time.Minute
	errorInterval = time.Minute
	// budgetRecheckInterval bounds a wait for the request limits, so a
	// raised limit takes effect soon.
	budgetRecheckInterval = time.Minute
)

var (
	ErrSpotifyUnavailable = errors.New("Spotify is not configured")
	ErrAdminRequired      = errors.New("the lookup account must be an administrator")
	ErrApplyInProgress    = errors.New("an ISRC apply is already in progress")
)

type ISRCClient interface {
	LookupISRC(ctx context.Context, userID, trackID string, slowdown time.Duration) (string, error)
}

type Service struct {
	db            *storage.Store
	spotify       ISRCClient
	musicBrainz   *MusicBrainzClient
	importsActive func() bool
	logger        *slog.Logger
	wakeISRC      chan struct{}

	// Serializes admin commands with registration of the in-flight lookup.
	lookupMu     sync.Mutex
	cancelLookup context.CancelFunc
}

func New(db *storage.Store, spotify ISRCClient, musicBrainz *MusicBrainzClient, logger *slog.Logger, importsActive func() bool) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		db: db, spotify: spotify, musicBrainz: musicBrainz, logger: logger, importsActive: importsActive,
		wakeISRC: make(chan struct{}, 1),
	}
}

// MusicBrainzEnabled reports whether the MusicBrainz genre worker runs.
func (s *Service) MusicBrainzEnabled() bool {
	return s.musicBrainz != nil
}

// Run has one owner per database. It returns after both workers stop on cancellation.
func (s *Service) Run(ctx context.Context) error {
	var group sync.WaitGroup
	if s.musicBrainz != nil {
		group.Go(func() { s.runMusicBrainz(ctx) })
	}
	s.runISRC(ctx)
	group.Wait()
	return ctx.Err()
}

func (s *Service) wake() {
	select {
	case s.wakeISRC <- struct{}{}:
	default:
	}
}

func wait(ctx context.Context, duration time.Duration, wake <-chan struct{}) {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-wake:
	case <-timer.C:
	}
}

func optionalTime(t time.Time) sql.NullInt64 {
	if t.IsZero() {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: t.UnixMilli(), Valid: true}
}

func savedTime(t sql.NullInt64) time.Time {
	if t.Valid {
		return time.UnixMilli(t.Int64).UTC()
	}
	return time.Time{}
}
