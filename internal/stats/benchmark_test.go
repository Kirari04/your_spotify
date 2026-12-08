package stats

import (
	"strconv"
	"testing"
	"time"
)

func BenchmarkHistory(b *testing.B) {
	const count = 650_000
	ids := make([]string, 120_000)
	for i := range ids {
		ids[i] = strconv.Itoa(i)
	}

	loc := zone(b, "Europe/Berlin")
	start := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	listenAt := func(i int) Listen {
		// Five listens per session, slightly different durations and pauses.
		offset := time.Duration(i)*4*time.Minute + time.Duration(i/5)*15*time.Minute
		return Listen{
			PlayedAt:        start.Add(offset),
			DurationMS:      180_000 + int64(i%13)*1_000,
			TrackID:         ids[i%len(ids)],
			AlbumID:         ids[(i/7)%30_000],
			PrimaryArtistID: ids[(i/17)%15_000],
		}
	}
	materialize := func() []Listen {
		listens := make([]Listen, count)
		for i := range listens {
			listens[i] = listenAt(i)
		}
		return listens
	}
	end := listenAt(count - 1).PlayedAt.Add(time.Minute)
	discoveryStart := start.AddDate(0, 3, 0)

	b.Run("Overview", func(b *testing.B) {
		listens := materialize()
		b.ReportAllocs()
		for b.Loop() {
			SummarizeListening(listens, loc, end)
		}
	})
	b.Run("Discoveries", func(b *testing.B) {
		listens := materialize()
		b.ReportAllocs()
		for b.Loop() {
			Discoveries(listens, discoveryStart, end, 5)
		}
	})
	b.Run("Sessions", func(b *testing.B) {
		listens := materialize()
		b.ReportAllocs()
		for b.Loop() {
			LongestSessions(listens, 10*time.Minute, 5)
		}
	})

	// Generate records on demand to exercise the iterator paths without a
	// materialized input. This measures the stats code without a SQL driver.
	stream := func(yield func(Listen) bool) {
		for i := range count {
			if !yield(listenAt(i)) {
				break
			}
		}
	}
	b.Run("OverviewStream", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			SummarizeListeningSeq(stream, loc, end)
		}
	})
	b.Run("DiscoveriesStream", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			DiscoveriesSeq(stream, discoveryStart, end, 5)
		}
	})
	b.Run("SessionsStream", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			LongestSessionsSeq(stream, 10*time.Minute, 5)
		}
	})
}
