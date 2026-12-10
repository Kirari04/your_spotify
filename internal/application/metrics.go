package application

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type runtimeMetrics struct {
	handler            http.Handler
	logFrames          prometheus.Gauge
	checkpointedFrames prometheus.Gauge
	lastCheckpoint     prometheus.Gauge
}

// Keep the lifetime and warning window in sync with web/src/spotifyAuthorization.ts.
const spotifyReauthDueAge = (180 - 14) * 24 * time.Hour

var (
	spotifyReauthDue = prometheus.NewDesc(
		"yourspotify_spotify_accounts_reauth_due",
		"Accounts within 14 days of estimated Spotify authorization expiry or past that estimate, excluding accounts already marked as requiring reauthorization.",
		nil, nil,
	)
	spotifyReauthRequired = prometheus.NewDesc(
		"yourspotify_spotify_accounts_reauth_required",
		"Accounts marked as requiring Spotify reauthorization.",
		nil, nil,
	)
)

type spotifyReauthCollector struct{ db *storage.Store }

func (c spotifyReauthCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- spotifyReauthDue
	ch <- spotifyReauthRequired
}

func (c spotifyReauthCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cutoff := sql.NullInt64{Int64: time.Now().Add(-spotifyReauthDueAge).UnixMilli(), Valid: true}
	counts, err := c.db.Read().CountSpotifyReauthorization(ctx, cutoff)
	if err != nil {
		// Omit the counts on a read failure so the scrape does not report a false zero.
		return
	}
	ch <- prometheus.MustNewConstMetric(spotifyReauthDue, prometheus.GaugeValue, float64(counts.ReauthDue))
	ch <- prometheus.MustNewConstMetric(spotifyReauthRequired, prometheus.GaugeValue, float64(counts.ReauthRequired))
}

func newRuntimeMetrics(db *storage.Store, importRows func() uint64) *runtimeMetrics {
	registry := prometheus.NewRegistry()
	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		spotifyReauthCollector{db: db},
	)
	counter := func(name, help string, value func() float64) {
		registry.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{Name: name, Help: help}, value))
	}
	counter("yourspotify_sqlite_writer_waits_total", "SQLite transactions that waited for the writer connection.",
		func() float64 { return float64(db.WriterStats().WaitCount) })
	counter("yourspotify_sqlite_writer_wait_seconds_total", "Time spent waiting for the SQLite writer connection.",
		func() float64 { return db.WriterStats().WaitDuration.Seconds() })
	counter("yourspotify_sqlite_write_busy_total", "SQLite write transactions that returned SQLITE_BUSY.",
		func() float64 { return float64(db.BusyWrites()) })
	if importRows != nil {
		counter("yourspotify_history_import_rows_processed_total", "History import source rows processed in committed batches.",
			func() float64 { return float64(importRows()) })
	}
	registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "yourspotify_sqlite_wal_bytes", Help: "Size of the SQLite write-ahead log on disk.",
	}, func() float64 {
		size, _ := db.WALSize()
		return float64(size)
	}))
	gauge := func(name, help string) prometheus.Gauge {
		result := prometheus.NewGauge(prometheus.GaugeOpts{Name: name, Help: help})
		registry.MustRegister(result)
		return result
	}
	return &runtimeMetrics{
		handler:            promhttp.HandlerFor(registry, promhttp.HandlerOpts{}),
		logFrames:          gauge("yourspotify_sqlite_wal_frames", "WAL frames at the last passive checkpoint."),
		checkpointedFrames: gauge("yourspotify_sqlite_wal_checkpointed_frames", "WAL frames copied by the last passive checkpoint."),
		lastCheckpoint:     gauge("yourspotify_sqlite_wal_checkpoint_timestamp_seconds", "Unix time of the last successful passive checkpoint."),
	}
}

func (m *runtimeMetrics) observeCheckpoints(ctx context.Context, db *storage.Store) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deadline, cancel := context.WithTimeout(ctx, time.Second)
			result, err := db.Checkpoint(deadline)
			cancel()
			if err == nil && result.LogFrames >= 0 {
				m.logFrames.Set(float64(result.LogFrames))
				m.checkpointedFrames.Set(float64(result.CheckpointedFrames))
				m.lastCheckpoint.SetToCurrentTime()
			}
		}
	}
}
