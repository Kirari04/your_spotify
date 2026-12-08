package insightsrpc

import (
	"context"
	"fmt"
	"math/rand"
	"testing"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
)

type syntheticHistory struct {
	listens, tracks, artists, years int
}

// BenchmarkInsightViews sizes describe the requested owner's stored history.
// A second owner contributes another 10% of the requested owner's rows.
func BenchmarkInsightViews(b *testing.B) {
	for _, size := range []syntheticHistory{{158_000, 15_000, 1_400, 5}, {633_000, 48_000, 4_300, 10}} {
		b.Run(fmt.Sprint(size.listens), func(b *testing.B) {
			f := fixture(b)
			seedSyntheticHistory(b, f, size)
			views := []struct {
				name string
				run  func(context.Context) error
			}{
				{"habits", func(ctx context.Context) error { _, err := f.svc.GetHabits(ctx, &v1.GetHabitsRequest{}); return err }},
				{"story", func(ctx context.Context) error { _, err := f.svc.GetStory(ctx, &v1.GetStoryRequest{}); return err }},
				{"recap", func(ctx context.Context) error {
					_, err := f.svc.GetRecap(ctx, &v1.GetRecapRequest{Year: 2025})
					return err
				}},
				{"discoveries", func(ctx context.Context) error {
					_, err := f.svc.GetDiscoveries(ctx, &v1.GetDiscoveriesRequest{})
					return err
				}},
				{"taste", func(ctx context.Context) error { _, err := f.svc.GetTaste(ctx, &v1.GetTasteRequest{}); return err }},
			}
			for _, view := range views {
				b.Run(view.name+"/cold", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						b.StopTimer()
						f.svc.cache = newInsightCache()
						b.StartTimer()
						must(b, view.run(b.Context()))
					}
				})
				b.Run(view.name+"/cached", func(b *testing.B) {
					must(b, view.run(b.Context()))
					b.ReportAllocs()
					for b.Loop() {
						must(b, view.run(b.Context()))
					}
				})
			}
		})
	}
}

func seedSyntheticHistory(b *testing.B, f testFixture, size syntheticHistory) {
	b.Helper()
	ctx := b.Context()
	tx, err := f.db.BeginTx(ctx, nil)
	must(b, err)
	defer tx.Rollback()
	exec := func(query string, args ...any) {
		_, err := tx.ExecContext(ctx, query, args...)
		must(b, err)
	}
	exec(`
WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i+1 < ?)
INSERT INTO artists (id, spotify_id, name, metadata_json)
SELECT i+100, printf('synthetic-artist-%08d', i), 'Artist ' || i, '{"genres":["genre-' || (i % 80) || '"]}' FROM n`, size.artists)
	exec(`
WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i+1 < ?)
INSERT INTO albums (id, spotify_id, name, cover_url, metadata_json)
SELECT i+100, printf('synthetic-album-%08d', i), 'Album ' || i, '',
       '{"release_date":"' || (1960 + i % 66) || '","album_type":"album"}' FROM n`, size.tracks/4)
	exec(`
WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i+1 < ?)
INSERT INTO tracks (id, spotify_id, name, album_id, duration_ms, metadata_json)
SELECT i+100, printf('synthetic-track-%08d', i), 'Track ' || i, 100+i/4,
       150000 + i % 100000, CASE WHEN i % 5 = 0 THEN '{"explicit":true}' ELSE '{}' END FROM n`, size.tracks)
	exec(`INSERT INTO track_artists (track_id, position, artist_id) SELECT id, 0, 100 + (id-100)/4 % ? FROM tracks WHERE id >= 100`, size.artists)
	insert, err := tx.PrepareContext(ctx, `
INSERT INTO listens (user_id, track_id, original_track_id, album_id, primary_artist_id, played_at_ms,
                     duration_ms, removed, artist_blacklisted, legacy_hidden)
VALUES (?, ?, ?, ?, NULLIF(?,0), ?, ?, ?, ?, ?)`)
	must(b, err)
	defer insert.Close()

	rng := rand.New(rand.NewSource(42))
	popular := rand.NewZipf(rng, 1.15, 3, uint64(size.tracks-1))
	start := time.Date(2026-size.years, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	for i := range size.listens {
		// Five-minute slots clustered into sessions, with gaps between sessions.
		slotsPerDay := size.listens / (size.years * 365)
		day, slot := i/slotsPerDay, i%slotsPerDay
		at := start + int64(day)*86_400_000 + int64(6*60+slot/12*120+slot%12*5)*60_000
		track := rng.Intn(size.tracks)
		if rng.Intn(10) < 6 {
			track = int(popular.Uint64())
		}
		artist := 100 + track/4%size.artists
		if i%127 == 0 {
			artist = 0
		}
		_, err := insert.ExecContext(ctx, 1, track+100, track+100, track/4+100, artist, at,
			150_000+track%100_000, i%131 == 0, i%137 == 0, i%139 == 0)
		must(b, err)
		if i%10 == 0 {
			_, err = insert.ExecContext(ctx, 2, track+100, track+100, track/4+100, artist, at+1000, 155_000, false, false, false)
			must(b, err)
		}
	}
	exec(`
INSERT INTO listen_artists (listen_id, position, artist_id, user_id, played_at_ms)
SELECT id, 0, primary_artist_id, user_id, played_at_ms FROM listens WHERE primary_artist_id IS NOT NULL`)
	exec(`
INSERT INTO listen_artists (listen_id, position, artist_id, user_id, played_at_ms)
SELECT id, 1, 100 + (primary_artist_id-99) % ?, user_id, played_at_ms
FROM listens WHERE primary_artist_id IS NOT NULL AND id % 10 = 0`, size.artists)
	exec("ANALYZE")
	must(b, tx.Commit())
}
