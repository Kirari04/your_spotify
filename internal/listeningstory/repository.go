// Package listeningstory calculates story, hooked-listening, and annual
// comparison statistics. Repository callers authorize the selected account.
package listeningstory

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

var ErrInvalidQuery = errors.New("invalid listening story query")

type Repository struct {
	readStats func(context.Context, func(*storedb.Queries) error) error
}

func New(store *storage.Store) *Repository {
	return &Repository{readStats: store.ReadStats}
}

// OnSnapshot reuses the caller's read transaction across related results.
func OnSnapshot(q *storedb.Queries) *Repository {
	return &Repository{readStats: func(_ context.Context, run func(*storedb.Queries) error) error {
		return run(q)
	}}
}

type Options struct {
	UserID           int64
	InstanceTimezone *time.Location
	Now              time.Time // Defaults to the current time.
}

type calendar struct {
	loc       *time.Location
	now       time.Time
	weekStart time.Weekday
	metric    string
}

func (r *Repository) read(ctx context.Context, opts Options, run func(*storedb.Queries, calendar) error) error {
	if opts.UserID <= 0 {
		return ErrInvalidQuery
	}
	return r.readStats(ctx, func(q *storedb.Queries) error {
		settings, err := q.GetUserSettings(ctx, opts.UserID)
		if err != nil {
			return err
		}
		loc, err := readstats.ListeningTimezone(settings.Timezone.String, opts.InstanceTimezone)
		if err != nil {
			return err
		}
		now := opts.Now
		if now.IsZero() {
			now = time.Now()
		}
		return run(q, calendar{loc, now.In(loc), time.Weekday(settings.WeekStartsOn), settings.MetricUsed})
	})
}

// Spotify IDs are ASCII alphanumeric. Legacy localeCompare orders them by
// letter ignoring case first, and puts lowercase first when only case differs.
func compareIDs(a, b string) int {
	return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(b, a))
}
