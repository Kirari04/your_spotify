package application

import (
	"path/filepath"
	"testing"

	"github.com/Kirari04/your_spotify/internal/oauthflow"
	"github.com/Kirari04/your_spotify/internal/storage"
)

// Only Spotify sign-ups start the getting-started flow, and a repeat Spotify
// sign-in never restarts it.
func TestSpotifySignUpStartsOnboarding(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := repository{db: db, timezone: "Europe/Helsinki"}
	account := oauthflow.Account{SpotifyID: "listener", DisplayName: "Listener", AccessToken: "fixture-access"}
	id, err := repo.SaveSpotifyLogin(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	onboarding, err := db.Read().GetAccountOnboarding(ctx, id)
	if err != nil || !onboarding.GettingStartedPending || !onboarding.StatsHintPending || onboarding.HistoryReadyState != "eligible" {
		t.Fatalf("new account onboarding = %+v, error %v", onboarding, err)
	}
	if err := db.Write(ctx, func(tx *storage.Tx) error { return tx.FinishGettingStarted(ctx, id) }); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveSpotifyLogin(ctx, account); err != nil {
		t.Fatal(err)
	}
	if onboarding, err := db.Read().GetAccountOnboarding(ctx, id); err != nil || onboarding.GettingStartedPending {
		t.Fatalf("repeat Spotify sign-in restarted getting started: %+v, error %v", onboarding, err)
	}
}
