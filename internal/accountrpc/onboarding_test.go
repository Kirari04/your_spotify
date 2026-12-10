package accountrpc_test

import (
	"database/sql"
	"testing"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func nullInt(value int64) sql.NullInt64 { return sql.NullInt64{Int64: value, Valid: true} }

func TestOnboardingProgress(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	state := new(v1.GetOnboardingResponse)
	// Accounts without a row, such as migrated ones, have nothing pending.
	rpc(t, f, userCookie, "GetOnboarding", "{}", 200, state)
	assertProto(t, state.GetOnboarding(), &v1.Onboarding{})
	rpc(t, f, "", "GetOnboarding", "{}", 401, nil)
	rpc(t, f, userCookie, "FinishOnboardingStep", `{"step":"ONBOARDING_STEP_UNSPECIFIED"}`, 400, nil)

	must(t, f.db.Write(ctx, func(tx *storage.Tx) error { return tx.StartAccountOnboarding(ctx, f.user) }))
	rpc(t, f, userCookie, "GetOnboarding", "{}", 200, state)
	assertProto(t, state.GetOnboarding(), &v1.Onboarding{GettingStartedPending: true, StatsHintPending: true})

	finished := new(v1.FinishOnboardingStepResponse)
	rpc(t, f, userCookie, "FinishOnboardingStep", `{"step":"ONBOARDING_STEP_GETTING_STARTED"}`, 200, finished)
	assertProto(t, finished.GetOnboarding(), &v1.Onboarding{StatsHintPending: true})
	// Finishing again or finishing a step that is not due changes nothing.
	rpc(t, f, userCookie, "FinishOnboardingStep", `{"step":"ONBOARDING_STEP_GETTING_STARTED"}`, 200, finished)
	rpc(t, f, userCookie, "FinishOnboardingStep", `{"step":"ONBOARDING_STEP_HISTORY_READY"}`, 200, finished)
	assertProto(t, finished.GetOnboarding(), &v1.Onboarding{StatsHintPending: true})

	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	oldest := time.Date(2014, 3, 2, 10, 0, 0, 0, time.UTC)
	must(t, f.db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.MarkHistoryReady(ctx, storedb.MarkHistoryReadyParams{
			UserID: f.user, Added: nullInt(1234), OldestMS: nullInt(oldest.UnixMilli()), AtMS: nullInt(at.UnixMilli()),
		})
		return err
	}))
	rpc(t, f, userCookie, "GetOnboarding", "{}", 200, state)
	ready := state.GetOnboarding().GetHistoryReady()
	if !state.GetOnboarding().GetHistoryReadyPending() || ready.GetAddedPlays() != 1234 ||
		!ready.GetOldestPlay().AsTime().Equal(oldest) || !ready.GetFinishedAt().AsTime().Equal(at) {
		t.Fatalf("history ready state %v", state.GetOnboarding())
	}
	rpc(t, f, userCookie, "FinishOnboardingStep", `{"step":"ONBOARDING_STEP_HISTORY_READY"}`, 200, finished)
	if finished.GetOnboarding().GetHistoryReadyPending() || finished.GetOnboarding().GetHistoryReady().GetAddedPlays() != 1234 {
		t.Fatalf("seen welcome lost its payoff: %v", finished.GetOnboarding())
	}
	// A later import never starts the welcome again.
	must(t, f.db.Write(ctx, func(tx *storage.Tx) error {
		n, err := tx.MarkHistoryReady(ctx, storedb.MarkHistoryReadyParams{UserID: f.user, Added: nullInt(5), OldestMS: nullInt(0), AtMS: nullInt(0)})
		if n != 0 {
			t.Errorf("second import changed %d rows", n)
		}
		return err
	}))
	rpc(t, f, adminCookie, "GetOnboarding", "{}", 200, state)
	assertProto(t, state.GetOnboarding(), &v1.Onboarding{})
}

// Accounts whose imported history predates onboarding progress can replay the
// welcome, which then makes no claim about a single import.
func TestOnboardingWithoutRecordedImport(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	must(t, f.db.Write(ctx, func(tx *storage.Tx) error { return tx.MarkLegacyHistoryReadySeen(ctx, f.user) }))
	state := new(v1.GetOnboardingResponse)
	rpc(t, f, userCookie, "GetOnboarding", "{}", 200, state)
	assertProto(t, state.GetOnboarding(), &v1.Onboarding{HistoryReady: &v1.HistoryReady{}})
}
