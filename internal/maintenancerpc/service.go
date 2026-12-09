// Package maintenancerpc exposes instance maintenance to signed-in administrators.
package maintenancerpc

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/enrichment"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"github.com/Kirari04/your_spotify/internal/updatecheck"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const readTimeout = 10 * time.Second

type Service struct {
	db          *storage.Store
	jobs        *enrichment.Service
	updates     *updatecheck.Checker // Nil when update checks are turned off.
	requireUser func(context.Context) (int64, error)
	logger      *slog.Logger
}

var _ yourspotifyv1connect.MaintenanceServiceHandler = (*Service)(nil)

func New(db *storage.Store, jobs *enrichment.Service, updates *updatecheck.Checker, requireUser func(context.Context) (int64, error), logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{db: db, jobs: jobs, updates: updates, requireUser: requireUser, logger: logger}
}

func (s *Service) requireAdmin(ctx context.Context) (storedb.User, error) {
	id, err := s.requireUser(ctx)
	if err != nil {
		return storedb.User{}, err
	}
	user, err := s.db.Read().GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return storedb.User{}, connect.NewError(connect.CodeUnauthenticated, "sign in to continue")
	}
	if err != nil {
		return storedb.User{}, s.rpcError(ctx, "load maintenance administrator", err)
	}
	if !user.Admin {
		return storedb.User{}, connect.NewError(connect.CodePermissionDenied, "administrator access required")
	}
	return user, nil
}

func (s *Service) GetISRCStatus(ctx context.Context, _ *yourspotifyv1.GetISRCStatusRequest) (*yourspotifyv1.GetISRCStatusResponse, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	status, err := s.jobs.ISRCStatus(ctx)
	if err != nil {
		return nil, s.rpcError(ctx, "read ISRC status", err)
	}
	return &yourspotifyv1.GetISRCStatusResponse{
		LookupAvailable: s.jobs.ISRCLookupAvailable(), LookupState: status.LookupState,
		RetryAt: timestamp(status.RetryAt), SlowdownMs: uint64(status.Slowdown.Milliseconds()),
		Checked: uint64(status.Checked), Found: uint64(status.Found), Missing: uint64(status.None), Remaining: uint64(status.Remaining),
		Applying: status.Applying, TracksMerged: uint64(status.TracksMerged),
		ListensRepointed: uint64(status.ListensRepointed), IsrcsStored: uint64(status.ISRCsStored), ApplyCompletedAt: timestamp(status.ApplyCompletedAt),
	}, nil
}

func (s *Service) StartISRCLookup(ctx context.Context, _ *yourspotifyv1.StartISRCLookupRequest) (*yourspotifyv1.StartISRCLookupResponse, error) {
	user, err := s.requireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if user.SpotifyReauthRequired {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "sign in to Spotify again before starting the lookup")
	}
	if err := s.jobs.StartISRC(ctx, user.SpotifyID); err != nil {
		return nil, s.rpcError(ctx, "start ISRC lookup", err)
	}
	return &yourspotifyv1.StartISRCLookupResponse{}, nil
}

func (s *Service) PauseISRCLookup(ctx context.Context, _ *yourspotifyv1.PauseISRCLookupRequest) (*yourspotifyv1.PauseISRCLookupResponse, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	if err := s.jobs.PauseISRC(ctx); err != nil {
		return nil, s.rpcError(ctx, "pause ISRC lookup", err)
	}
	return &yourspotifyv1.PauseISRCLookupResponse{}, nil
}

func (s *Service) PreviewISRCMerge(ctx context.Context, req *yourspotifyv1.PreviewISRCMergeRequest) (*yourspotifyv1.PreviewISRCMergeResponse, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	if req.Limit > 50 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "preview limit must be at most 50")
	}
	if len(req.AfterIsrc) > 256 || strings.ContainsRune(req.AfterIsrc, 0) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid ISRC preview cursor")
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	plan, err := s.jobs.PreviewISRC(ctx, req.AfterIsrc, int(req.Limit))
	if err != nil {
		return nil, s.rpcError(ctx, "preview ISRC merge", err)
	}
	response := &yourspotifyv1.PreviewISRCMergeResponse{
		NextIsrc: plan.NextISRC, TracksToMerge: uint64(plan.TracksToMerge),
		ListensToRepoint: uint64(plan.ListensToRepoint), IsrcsToStore: uint64(plan.ISRCsToStore),
	}
	for _, group := range plan.Groups {
		msg := &yourspotifyv1.ISRCMergeGroup{
			Isrc: group.ISRC, Primary: trackSummary(group.Primary), SecondaryCount: uint64(group.SecondaryCount),
			ListensToRepoint: uint64(group.ListensToRepoint),
		}
		for _, track := range group.Secondaries {
			msg.Secondaries = append(msg.Secondaries, trackSummary(track))
		}
		response.Groups = append(response.Groups, msg)
	}
	return response, nil
}

func (s *Service) ApplyISRCMerge(ctx context.Context, req *yourspotifyv1.ApplyISRCMergeRequest) (*yourspotifyv1.ApplyISRCMergeResponse, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	if !req.Confirmed {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "confirm the instance-wide merge first")
	}
	if err := s.jobs.ApplyISRC(ctx); err != nil {
		return nil, s.rpcError(ctx, "queue ISRC merge", err)
	}
	return &yourspotifyv1.ApplyISRCMergeResponse{}, nil
}

func trackSummary(track enrichment.TrackSummary) *yourspotifyv1.ISRCTrackSummary {
	return &yourspotifyv1.ISRCTrackSummary{
		Id: track.ID, Name: track.Name, Artist: track.Artist, Album: track.Album,
		CoverUrl: track.CoverURL, Plays: uint64(track.Plays),
	}
}

func timestamp(at time.Time) *timestamppb.Timestamp {
	if at.IsZero() {
		return nil
	}
	return timestamppb.New(at)
}

func savedTimestamp(at sql.NullInt64) *timestamppb.Timestamp {
	if !at.Valid {
		return nil
	}
	return timestamp(time.UnixMilli(at.Int64))
}

func (s *Service) rpcError(ctx context.Context, operation string, err error) error {
	switch {
	case errors.Is(err, enrichment.ErrSpotifyUnavailable), errors.Is(err, enrichment.ErrApplyInProgress):
		return connect.NewError(connect.CodeFailedPrecondition, err.Error())
	case errors.Is(err, enrichment.ErrAdminRequired):
		return connect.NewError(connect.CodePermissionDenied, "administrator access required")
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "maintenance request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "maintenance request timed out")
	default:
		s.logger.ErrorContext(ctx, operation, "error", err)
		return connect.NewError(connect.CodeInternal, "maintenance data is temporarily unavailable")
	}
}
