package accountrpc

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"connectrpc.com/connect/v2"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (s *service) GetOnboarding(ctx context.Context, _ *v1.GetOnboardingRequest) (*v1.GetOnboardingResponse, error) {
	id, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	row, err := s.db.Read().GetAccountOnboarding(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, rpcError(ctx, err)
	}
	return &v1.GetOnboardingResponse{Onboarding: onboardingMessage(row)}, nil
}

// FinishOnboardingStep records that an automatic prompt was shown and closed.
// Finishing a step that is not pending changes nothing, so replays and
// repeated requests are safe.
func (s *service) FinishOnboardingStep(ctx context.Context, req *v1.FinishOnboardingStepRequest) (*v1.FinishOnboardingStepResponse, error) {
	id, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	var finish func(*storage.Tx) error
	switch req.GetStep() {
	case v1.OnboardingStep_ONBOARDING_STEP_GETTING_STARTED:
		finish = func(tx *storage.Tx) error { return tx.FinishGettingStarted(ctx, id) }
	case v1.OnboardingStep_ONBOARDING_STEP_STATS_HINT:
		finish = func(tx *storage.Tx) error { return tx.FinishStatsHint(ctx, id) }
	case v1.OnboardingStep_ONBOARDING_STEP_HISTORY_READY:
		finish = func(tx *storage.Tx) error { return tx.FinishHistoryReady(ctx, id) }
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "step must be a known onboarding step")
	}
	var row storedb.AccountOnboarding
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		if err := finish(tx); err != nil {
			return err
		}
		var err error
		row, err = tx.GetAccountOnboarding(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			row, err = storedb.AccountOnboarding{}, nil
		}
		return err
	})
	if err != nil {
		return nil, ownerError(ctx, err)
	}
	return &v1.FinishOnboardingStepResponse{Onboarding: onboardingMessage(row)}, nil
}

// onboardingMessage reads a missing row (the zero value) as nothing pending.
func onboardingMessage(row storedb.AccountOnboarding) *v1.Onboarding {
	message := &v1.Onboarding{
		GettingStartedPending: row.GettingStartedPending,
		StatsHintPending:      row.StatsHintPending,
		HistoryReadyPending:   row.HistoryReadyState == "pending",
	}
	if row.HistoryReadyState == "pending" || row.HistoryReadyState == "seen" {
		ready := &v1.HistoryReady{AddedPlays: uint64(max(0, row.HistoryReadyAdded.Int64))}
		if row.HistoryReadyOldestMS.Valid {
			ready.OldestPlay = timestamppb.New(time.UnixMilli(row.HistoryReadyOldestMS.Int64))
		}
		if row.HistoryReadyAtMS.Valid {
			ready.FinishedAt = timestamppb.New(time.UnixMilli(row.HistoryReadyAtMS.Int64))
		}
		message.HistoryReady = ready
	}
	return message
}
