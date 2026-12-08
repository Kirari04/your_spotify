package storage

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func TestAccountCredentialsAndSession(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	f := createFixture(t, db)
	hash := sha256.Sum256([]byte("session fixture"))
	now := time.Now().UnixMilli()

	must(t, db.Write(ctx, func(tx *Tx) error {
		if err := tx.SetUserShareToken(ctx, storedb.SetUserShareTokenParams{ID: f.user, ShareToken: asText("shared-fixture")}); err != nil {
			return err
		}
		old, err := tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
			UserID: f.user, AccessToken: asText("access"), RefreshToken: asText("refresh"), TokenType: "Bearer",
		})
		if err != nil {
			return err
		}
		current, err := tx.RefreshSpotifyCredentials(ctx, storedb.RefreshSpotifyCredentialsParams{
			UserID: f.user, AccessToken: asText("new-access"), ExpectedRevision: old.Revision, TokenType: "Bearer",
		})
		if err != nil {
			return err
		}
		if current.Revision != old.Revision+1 || current.RefreshToken != asText("refresh") {
			return fmt.Errorf("refresh failed to preserve the refresh token or advance the revision")
		}
		updated, err := tx.MarkSpotifyReauthRequiredIfCurrent(ctx, storedb.MarkSpotifyReauthRequiredIfCurrentParams{
			UserID: f.user, ExpectedRevision: old.Revision,
		})
		if err != nil {
			return err
		}
		if updated != 0 {
			return fmt.Errorf("stale authorization failure updated %d users", updated)
		}
		return tx.CreateSession(ctx, storedb.CreateSessionParams{
			TokenHash: hash[:], UserID: f.user, ExpiresAtMS: now + 1000,
		})
	}))
	user, err := db.Read().GetUserByShareToken(ctx, asText("shared-fixture"))
	must(t, err)
	if user.ID != f.user || !user.Admin || user.SpotifyReauthRequired {
		t.Fatalf("shared user = %+v", user)
	}
	settings, err := db.Read().GetUserSettings(ctx, user.ID)
	must(t, err)
	if settings.WeekStartsOn != 1 || settings.MetricUsed != "number" || !settings.HistoryLine {
		t.Fatalf("new user settings = %+v", settings)
	}

	session, err := db.Read().GetSessionUser(ctx, storedb.GetSessionUserParams{TokenHash: hash[:], NowMS: now})
	must(t, err)
	if session.ID != user.ID {
		t.Fatalf("session user = %d, want %d", session.ID, user.ID)
	}
	_, err = db.Read().GetSessionUser(ctx, storedb.GetSessionUserParams{TokenHash: hash[:], NowMS: now + 1000})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expired session lookup error = %v", err)
	}

	if err := db.Read().DeleteSession(ctx, hash[:]); err == nil {
		t.Fatal("read pool accepted a write")
	}
	err = db.Write(ctx, func(tx *Tx) error {
		return tx.CreateSession(ctx, storedb.CreateSessionParams{
			TokenHash: make([]byte, sha256.Size), UserID: f.other + 100, ExpiresAtMS: now + 1000,
		})
	})
	if err == nil {
		t.Fatal("writer accepted invalid foreign key")
	}
}

func TestSpotifyBudgetAndBlockState(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	now := time.Now().Truncate(time.Hour).UnixMilli()
	must(t, db.Write(ctx, func(tx *Tx) error {
		if err := tx.PutInstanceSettings(ctx, storedb.PutInstanceSettingsParams{SpotifyDailyBudget: 10}); err != nil {
			return err
		}
		if err := tx.AddSpotifyUsage(ctx, storedb.AddSpotifyUsageParams{
			HourMS: now, Dimension: "source", Label: "import", Count: 3,
		}); err != nil {
			return err
		}
		if err := tx.RecordSpotifyRequest(ctx, storedb.RecordSpotifyRequestParams{
			HourMS: now, Source: "import", Outcome: "ban",
		}); err != nil {
			return err
		}
		if err := tx.PutSpotifyBlock(ctx, storedb.PutSpotifyBlockParams{Kind: "ban", UntilMS: now + 2000}); err != nil {
			return err
		}
		return tx.PutSpotifyBlock(ctx, storedb.PutSpotifyBlockParams{Kind: "quota", UntilMS: now + 1000})
	}))
	prefs, err := db.Read().GetInstanceSettings(ctx)
	must(t, err)
	if prefs.SpotifyDailyBudget != 10 {
		t.Fatalf("daily budget = %d, want 10", prefs.SpotifyDailyBudget)
	}
	block, err := db.Read().GetSpotifyBlock(ctx)
	must(t, err)
	if block.Kind != "ban" || block.UntilMS != now+2000 {
		t.Fatalf("active Spotify block = %+v", block)
	}
	rows, err := db.Read().ListSpotifyUsage(ctx, storedb.ListSpotifyUsageParams{FirstHourMS: now, EndHourMS: now + time.Hour.Milliseconds()})
	must(t, err)
	if len(rows) != 2 || rows[0].Label != "ban" || rows[0].Count != 1 || rows[1].Label != "import" || rows[1].Count != 4 {
		t.Fatalf("usage rows = %+v", rows)
	}
}
