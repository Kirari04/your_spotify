// Package readstats serves dashboard analytics from a SQLite read snapshot.
// Callers authorize the selected accounts and supply request deadlines.
package readstats

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

var ErrInvalidQuery = errors.New("invalid stats query")

type Repository struct {
	store *storage.Store
}

func New(store *storage.Store) *Repository {
	return &Repository{store: store}
}

// Period filters timestamps strictly after Start and strictly before End.
// A nil bound is open-ended.
type Period struct {
	Start *time.Time
	End   *time.Time
}

type bounds struct {
	firstMS int64
	lastMS  int64
}

func (p Period) bounds() (bounds, error) {
	b := bounds{firstMS: math.MinInt64, lastMS: math.MaxInt64}
	if p.Start != nil {
		if p.Start.UTC().Year() < 1 || p.Start.UTC().Year() > 9999 {
			return bounds{}, ErrInvalidQuery
		}
		b.firstMS = p.Start.UnixMilli() + 1
	}
	if p.End != nil {
		if p.End.UTC().Year() < 1 || p.End.UTC().Year() > 9999 || (p.Start != nil && !p.Start.Before(*p.End)) {
			return bounds{}, ErrInvalidQuery
		}
		b.lastMS = p.End.UnixMilli()
		if p.End.Nanosecond()%int(time.Millisecond) == 0 {
			b.lastMS--
		}
	}
	return b, nil
}

type Scope struct {
	UserID int64
	Period Period
}

func (s Scope) bounds() (bounds, error) {
	if s.UserID <= 0 {
		return bounds{}, ErrInvalidQuery
	}
	return s.Period.bounds()
}

type ItemKind string

const (
	Song   ItemKind = "song"
	Album  ItemKind = "album"
	Artist ItemKind = "artist"
)

func (kind ItemKind) valid() bool {
	return kind == Song || kind == Album || kind == Artist
}

type Metric string

const (
	Plays    Metric = "number"
	Duration Metric = "duration"
)

// DateRange reports the UTC timestamps of the first and last matching plays.
type DateRange struct {
	First time.Time
	Last  time.Time
}

func timestamps(plays, first, last int64) *DateRange {
	if plays == 0 {
		return nil
	}
	return &DateRange{time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()}
}

// VisibleDateRange applies the same visibility predicate as the overview.
func (r *Repository) VisibleDateRange(ctx context.Context, scope Scope) (*DateRange, error) {
	b, err := scope.bounds()
	if err != nil {
		return nil, err
	}
	row, err := r.store.Read().GetVisibleStatsDateRange(ctx, storedb.GetVisibleStatsDateRangeParams{
		UserID: scope.UserID, FirstMS: b.firstMS, LastMS: b.lastMS,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return timestamps(1, row.FirstPlayedAtMS, row.LastPlayedAtMS), nil
}
