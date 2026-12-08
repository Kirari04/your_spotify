package readstats

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage"
)

func BenchmarkSQLiteDashboards(b *testing.B) {
	f := newFixture(b)
	db := fixtureValue[*sql.DB](b)(sql.Open("sqlite", f.path))
	defer db.Close()
	if _, err := db.ExecContext(b.Context(), `
        WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM n WHERE i < 999)
        INSERT INTO tracks (id, spotify_id, name, album_id, duration_ms)
        SELECT i + 100, 'synthetic-track-' || i, 'Song ' || i, 1 + i % 2, 120000 FROM n;
        WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM n WHERE i < 159999)
        INSERT INTO listens (user_id, track_id, original_track_id, album_id, primary_artist_id, played_at_ms,
                             duration_ms, removed, artist_blacklisted)
        SELECT i / 40000 + 1, 100 + i % 1000, 100 + i % 1000, 1 + i % 2, 1 + i % 2,
               1609459200000 + i * (120000 + i % 7 * 90000), 120000, i % 47 = 0, i % 59 = 0
        FROM n;
        ANALYZE;`); err != nil {
		b.Fatal(err)
	}

	scope := Scope{UserID: f.owner}
	b.Run("overview", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := f.repo.Overview(b.Context(), scope, OverviewOptions{Size: Day}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("sessions", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := f.repo.Sessions(b.Context(), scope, DefaultSessionGap, 10); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("top-songs", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := f.repo.Top(b.Context(), TopQuery{Scope: scope, Kind: Song, Metric: Duration, Limit: 50}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("collaborative-songs", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			query := CollaborativeQuery{
				UserIDs: []int64{f.owner, f.peer, f.empty}, Kind: Song, Mode: stats.CollaborativeAverage, Limit: 50,
			}
			if _, err := f.repo.Collaborative(b.Context(), query); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkSQLiteDetails(b *testing.B) {
	for _, size := range []int{160_000, 630_000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "stats.sqlite")
			store := fixtureValue[*storage.Store](b)(storage.Open(b.Context(), path))
			defer store.Close()
			db := fixtureValue[*sql.DB](b)(sql.Open("sqlite", path))
			defer db.Close()
			fixture := fixtureValue[[]byte](b)(os.ReadFile("../storage/storedb/testdata/stats_history.sql"))
			fixtureValue[sql.Result](b)(db.ExecContext(b.Context(), string(fixture), size))
			repo := New(store)
			for _, target := range []struct {
				kind ItemKind
				id   string
			}{
				{Artist, "artist-42"}, {Artist, "artist-500"}, {Album, "album-42"}, {Song, "track-414"},
			} {
				b.Run(target.id, func(b *testing.B) {
					query := DetailQuery{Scope: Scope{UserID: 1}, Kind: target.kind, SpotifyID: target.id, IncludeDays: true}
					b.ReportAllocs()
					for b.Loop() {
						if _, err := repo.Detail(b.Context(), query); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}
