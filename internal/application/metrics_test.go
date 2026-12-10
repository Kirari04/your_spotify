package application

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func TestSpotifyReauthorizationMetrics(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	handler := newRuntimeMetrics(db, nil).handler
	assertCounts := func(due, required int) {
		t.Helper()
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("scrape status %d: %s", recorder.Code, recorder.Body.String())
		}
		for name, count := range map[string]int{"due": due, "required": required} {
			line := fmt.Sprintf("\nyourspotify_spotify_accounts_reauth_%s %d\n", name, count)
			if !strings.Contains(recorder.Body.String(), line) {
				t.Errorf("scrape missing %q", strings.TrimSpace(line))
			}
		}
	}
	assertCounts(0, 0)
	now := time.Now()
	var dueID int64
	err = db.Write(ctx, func(tx *storage.Tx) error {
		for _, fixture := range []struct {
			name     string
			ageDays  int
			required bool
		}{
			{"fresh", 165, false},
			{"due", 166, false},
			{"overdue", 181, false},
			{"rejected", 181, true},
			{"unknown", 0, false},
			{"unknown-rejected", 0, true},
		} {
			user, err := tx.CreateUser(ctx, storedb.CreateUserParams{
				SpotifyID: fixture.name, SpotifyReauthRequired: fixture.required,
			})
			if err != nil {
				return err
			}
			if fixture.name == "due" {
				dueID = user.ID
			}
			if fixture.ageDays == 0 {
				continue
			}
			_, err = tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
				UserID: user.ID, TokenType: "Bearer",
				AuthorizedAtMS: sql.NullInt64{Int64: now.Add(-time.Duration(fixture.ageDays) * 24 * time.Hour).UnixMilli(), Valid: true},
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertCounts(2, 2)
	if err := db.Write(ctx, func(tx *storage.Tx) error {
		return tx.SetSpotifyReauthRequired(ctx, storedb.SetSpotifyReauthRequiredParams{ID: dueID, SpotifyReauthRequired: true})
	}); err != nil {
		t.Fatal(err)
	}
	assertCounts(1, 3)
}
