// Package statisticsrpc serves authenticated and shared dashboard statistics.
package statisticsrpc

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	ShareTokenHeader = "X-YourSpotify-Share-Token"
	queryTimeout     = 15 * time.Second
)

type Service struct {
	db               *storage.Store
	stats            *readstats.Repository
	requireUser      func(context.Context) (int64, error)
	instanceTimezone *time.Location
	albums           albumRequests
}

var _ yourspotifyv1connect.StatisticsServiceHandler = (*Service)(nil)

type Option func(*Service)

// WithInstanceTimezone sets the default for users without a valid preference.
func WithInstanceTimezone(timezone *time.Location) Option {
	return func(s *Service) { s.instanceTimezone = timezone }
}

// New uses the HTTP server's session check for authenticated calls.
func New(db *storage.Store, requireUser func(context.Context) (int64, error), options ...Option) *Service {
	s := &Service{db: db, stats: readstats.New(db), requireUser: requireUser,
		albums: albumRequests{slots: make(chan struct{}, 2)}}
	for _, option := range options {
		option(s)
	}
	return s
}

func (s *Service) sessionUser(ctx context.Context) (int64, error) {
	id, err := s.requireUser(ctx)
	if err != nil {
		return 0, err
	}
	if id <= 0 {
		return 0, connect.NewError(connect.CodeUnauthenticated, "sign in to continue")
	}
	return id, nil
}

func (s *Service) statisticsUser(ctx context.Context) (id int64, shared bool, err error) {
	if call, ok := connect.CallInfoForServerContext(ctx); ok && call.RequestHeader().Has(ShareTokenHeader) {
		tokens := call.RequestHeader().Values(ShareTokenHeader)
		if len(tokens) != 1 || tokens[0] == "" {
			return 0, false, invalidShareToken()
		}
		user, err := s.db.Read().GetUserByShareToken(ctx, sql.NullString{String: tokens[0], Valid: true})
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, invalidShareToken()
		}
		if err != nil {
			return 0, false, queryError(ctx, "resolve statistics share token", err)
		}
		return user.ID, true, nil
	}
	id, err = s.sessionUser(ctx)
	return id, false, err
}

func invalidShareToken() error {
	return connect.NewError(connect.CodeUnauthenticated, "invalid statistics share token")
}

func (s *Service) GetShareInfo(ctx context.Context, _ *yourspotifyv1.GetShareInfoRequest) (*yourspotifyv1.GetShareInfoResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	id, shared, err := s.statisticsUser(ctx)
	if err != nil {
		return nil, err
	}
	if !shared {
		return nil, invalidShareToken()
	}
	settings, err := s.db.Read().GetUserSettings(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, invalidShareToken()
	}
	if err != nil {
		return nil, queryError(ctx, "load shared calendar preferences", err)
	}
	zone := s.instanceTimezone
	if preference := settings.Timezone.String; preference != "" && preference != "Local" {
		if location, err := time.LoadLocation(preference); err == nil {
			zone = location
		}
	}
	if zone == nil {
		zone, err = time.LoadLocation("Europe/Paris")
		if err != nil {
			return nil, queryError(ctx, "load default timezone", err)
		}
	}
	start := uint32(settings.WeekStartsOn)
	return &yourspotifyv1.GetShareInfoResponse{
		Timezone: zone.String(), DateFormat: settings.DateFormat, WeekStartsOn: &start,
	}, nil
}

func requireAffinity(ctx context.Context, q *storedb.Queries) error {
	settings, err := q.GetInstanceSettings(ctx)
	if err != nil {
		return err
	}
	if !settings.AllowAffinity {
		return connect.NewError(connect.CodePermissionDenied, "affinity is disabled")
	}
	return nil
}

func scopeFor(userID int64, period *yourspotifyv1.ListeningPeriod) (readstats.Scope, error) {
	scope := readstats.Scope{UserID: userID}
	if start := period.GetStart(); start != nil {
		if err := start.CheckValid(); err != nil {
			return scope, connect.NewError(connect.CodeInvalidArgument, "invalid period start")
		}
		at := start.AsTime()
		scope.Period.Start = &at
	}
	if end := period.GetEnd(); end != nil {
		if err := end.CheckValid(); err != nil {
			return scope, connect.NewError(connect.CodeInvalidArgument, "invalid period end")
		}
		at := end.AsTime()
		scope.Period.End = &at
	}
	if scope.Period.Start != nil && scope.Period.End != nil && !scope.Period.Start.Before(*scope.Period.End) {
		return scope, connect.NewError(connect.CodeInvalidArgument, "period start must precede end")
	}
	return scope, nil
}

func itemKind(kind yourspotifyv1.CatalogKind) (readstats.ItemKind, error) {
	switch kind {
	case yourspotifyv1.CatalogKind_CATALOG_KIND_TRACK:
		return readstats.Song, nil
	case yourspotifyv1.CatalogKind_CATALOG_KIND_ALBUM:
		return readstats.Album, nil
	case yourspotifyv1.CatalogKind_CATALOG_KIND_ARTIST:
		return readstats.Artist, nil
	default:
		return "", connect.NewError(connect.CodeInvalidArgument, "kind must be track, album, or artist")
	}
}

func queryError(ctx context.Context, operation string, err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, context.Canceled.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded.Error())
	case errors.Is(err, readstats.ErrInvalidQuery):
		return connect.NewError(connect.CodeInvalidArgument, "invalid statistics query")
	}
	var rpcErr *connect.Error
	if errors.As(err, &rpcErr) {
		return rpcErr
	}
	slog.ErrorContext(ctx, operation, "error", err)
	return connect.NewError(connect.CodeInternal, "the server could not complete the request")
}
