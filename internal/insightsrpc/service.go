// Package insightsrpc serves the signed-in owner's listening insights.
package insightsrpc

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"time"

	"connectrpc.com/connect/v2"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/listeningstory"
	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/proto"
)

const (
	queryTimeout    = 15 * time.Second
	defaultLimit    = 10
	maxLimit        = 500
	maxInsightReads = 2
)

type Service struct {
	db               *storage.Store
	requireUser      func(context.Context) (int64, error)
	instanceTimezone *time.Location
	logger           *slog.Logger
	now              func() time.Time
	reads            chan struct{}
	cache            insightCache
}

var _ yourspotifyv1connect.InsightsServiceHandler = (*Service)(nil)

func New(db *storage.Store, requireUser func(context.Context) (int64, error), timezone *time.Location, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{db: db, requireUser: requireUser, instanceTimezone: timezone, logger: logger, now: time.Now,
		reads: make(chan struct{}, maxInsightReads),
		cache: newInsightCache(),
	}
}

type snapshot struct {
	ctx      context.Context
	q        *storedb.Queries
	settings storedb.UserSetting
	opts     listeningstory.Options
	story    *listeningstory.Repository
	stats    *readstats.Repository
	catalog  *readstats.SnapshotCatalog
}

func readInsight[T any, M interface {
	*T
	proto.Message
}](ctx context.Context, svc *Service, name string, request proto.Message, build func(snapshot) (M, error)) (M, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	userID, err := svc.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if userID <= 0 {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to continue")
	}
	out, err := cachedInsight(ctx, svc, userID, name, request, build)
	if err == nil {
		return out, nil
	}
	var connectErr *connect.Error
	switch {
	case errors.As(err, &connectErr):
		return nil, connectErr
	case errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
		return nil, connect.NewError(connect.CodeCanceled, context.Canceled.Error())
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded.Error())
	case errors.Is(err, listeningstory.ErrInvalidQuery) || errors.Is(err, readstats.ErrInvalidQuery):
		return nil, invalid("invalid insight query")
	}
	svc.logger.ErrorContext(ctx, "read listening insight", "view", name, "error", err)
	return nil, connect.NewError(connect.CodeInternal, "the server could not complete the request")
}

func cachedInsight[T any, M interface {
	*T
	proto.Message
}](ctx context.Context, svc *Service, userID int64, view string, request proto.Message, build func(snapshot) (M, error)) (M, error) {
	now := svc.now()
	if request == nil || proto.Size(request) > maxInsightRequest {
		result, _, err := buildInsight(ctx, svc, userID, now, build)
		return result, err
	}
	payload, err := proto.MarshalOptions{Deterministic: true}.Marshal(request)
	if err != nil {
		return nil, err
	}
	key := insightKey{owner: userID, view: view, request: string(payload), clock: now.Truncate(insightClockWindow).Unix()}
	for {
		key.version, err = svc.db.Read().GetInsightVersion(ctx, userID)
		if err != nil {
			return nil, err
		}
		data, claimed, err := svc.cache.acquire(ctx, key)
		if err != nil {
			return nil, err
		}
		if data != nil {
			out := M(new(T))
			return out, proto.Unmarshal(data, out)
		}
		if !claimed {
			continue
		}
		return fillInsight(ctx, svc, key, now, build)
	}
}

func fillInsight[M proto.Message](ctx context.Context, svc *Service, key insightKey, now time.Time, build func(snapshot) (M, error)) (M, error) {
	actual := key
	var message proto.Message
	defer func() { svc.cache.finish(key, actual, message) }()
	out, version, err := buildInsight(ctx, svc, key.owner, now, build)
	if err == nil {
		actual.version = version
		message = out
	}
	return out, err
}

func buildInsight[M proto.Message](ctx context.Context, svc *Service, userID int64, now time.Time, build func(snapshot) (M, error)) (M, storedb.GetInsightVersionRow, error) {
	var out M
	var version storedb.GetInsightVersionRow
	// Wait outside the shared SQLite pool so standard browsing can still read.
	select {
	case svc.reads <- struct{}{}:
		defer func() { <-svc.reads }()
	case <-ctx.Done():
		return out, version, ctx.Err()
	}
	err := svc.db.ReadStats(ctx, func(q *storedb.Queries) error {
		var err error
		version, err = q.GetInsightVersion(ctx, userID)
		if err != nil {
			return err
		}
		settings, err := q.GetUserSettings(ctx, userID)
		if err != nil {
			return err
		}
		loc, err := readstats.ListeningTimezone(settings.Timezone.String, svc.instanceTimezone)
		if err != nil {
			return err
		}
		out, err = build(snapshot{
			ctx: ctx, q: q, settings: settings,
			opts:  listeningstory.Options{UserID: userID, Now: now.In(loc), InstanceTimezone: loc},
			story: listeningstory.OnSnapshot(q), stats: readstats.OnSnapshot(q),
			catalog: readstats.NewSnapshotCatalog(ctx, q),
		})
		return err
	})
	return out, version, err
}

func invalid(message string) error {
	return connect.NewError(connect.CodeInvalidArgument, message)
}

func limitFor(limit uint32) int {
	if limit == 0 {
		return defaultLimit
	}
	return int(min(limit, maxLimit))
}

type period struct {
	readstats.Period
	firstMS, lastMS int64
}

func periodFor(input *v1.ListeningPeriod) (period, error) {
	out := period{firstMS: math.MinInt64, lastMS: math.MaxInt64}
	if start := input.GetStart(); start != nil {
		if start.CheckValid() != nil {
			return period{}, invalid("invalid period start")
		}
		at := start.AsTime()
		out.Start, out.firstMS = &at, at.UnixMilli()+1
	}
	if end := input.GetEnd(); end != nil {
		if end.CheckValid() != nil {
			return period{}, invalid("invalid period end")
		}
		at := end.AsTime()
		out.End, out.lastMS = &at, at.UnixMilli()
		if at.Nanosecond()%int(time.Millisecond) == 0 {
			out.lastMS--
		}
	}
	if out.Start != nil && out.End != nil && !out.Start.Before(*out.End) {
		return period{}, invalid("period start must precede end")
	}
	return out, nil
}

func timeOrZero(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return *at
}

// Keep trend payloads bounded while retaining the whole requested period.
const maxTrendSteps = 400

func (s snapshot) stepFor(p period, input, fallback v1.InsightStep) (readstats.BucketSize, error) {
	if input == v1.InsightStep_INSIGHT_STEP_UNSPECIFIED {
		input = fallback
	}
	var step readstats.BucketSize
	switch input {
	case v1.InsightStep_INSIGHT_STEP_DAY:
		step = readstats.Day
	case v1.InsightStep_INSIGHT_STEP_WEEK:
		step = readstats.Week
	case v1.InsightStep_INSIGHT_STEP_MONTH:
		step = readstats.Month
	case v1.InsightStep_INSIGHT_STEP_YEAR:
		step = readstats.Year
	default:
		return "", invalid("step must be day, week, month, or year")
	}
	dates, err := s.stats.VisibleDateRange(s.ctx, s.scope(p))
	if err != nil || dates == nil {
		return step, err
	}
	loc := s.opts.Now.Location()
	first, last := dates.First.In(loc), dates.Last.In(loc)
	// Pad for historical offset changes that can cross a calendar boundary.
	if step == readstats.Day && s.stepDay(last, step)-s.stepDay(first, step)+3 > maxTrendSteps {
		step = readstats.Week
	}
	if step == readstats.Week && (s.stepDay(last, step)-s.stepDay(first, step))/7+3 > maxTrendSteps {
		step = readstats.Month
	}
	months := 12*(last.Year()-first.Year()) + int(last.Month()-first.Month())
	if step == readstats.Month && months+3 > maxTrendSteps {
		step = readstats.Year
	}
	if last.Year()-first.Year()+3 > maxTrendSteps {
		return "", invalid("select a listening period spanning at most 398 years of history")
	}
	return step, nil
}

func (s snapshot) scope(p period) readstats.Scope {
	return readstats.Scope{UserID: s.opts.UserID, Period: p.Period}
}

func (s snapshot) hookStep(p period, step readstats.BucketSize) (listeningstory.SummaryStep, error) {
	if step == readstats.Year {
		return listeningstory.ByYear, nil
	}
	start, end := timeOrZero(p.Start), s.opts.Now
	if p.End != nil && p.End.Before(end) {
		end = *p.End
	}
	if p.Start == nil {
		dates, err := s.stats.VisibleDateRange(s.ctx, s.scope(p))
		if err != nil {
			return "", err
		}
		if dates == nil {
			return listeningstory.ByMonth, nil
		}
		start = dates.First
	}
	if !end.Before(start.In(s.opts.Now.Location()).AddDate(2, 1, 0)) {
		return listeningstory.ByYear, nil
	}
	return listeningstory.ByMonth, nil
}
