package application

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
	_ "time/tzdata"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/httpserver"
	"github.com/Kirari04/your_spotify/internal/importdb"
	"github.com/Kirari04/your_spotify/internal/importrpc"
	"github.com/Kirari04/your_spotify/internal/importservice"
	"github.com/Kirari04/your_spotify/internal/oauthflow"
	"github.com/Kirari04/your_spotify/internal/runhttp"
	"github.com/Kirari04/your_spotify/internal/session"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/statisticsrpc"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/webui"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const DatabaseName = "yourspotify.sqlite"

type Config struct {
	DataDirectory  string
	Address        string
	PublicURL      *url.URL
	Timezone       string
	WebDirectory   string
	SpotifyID      string
	SpotifySecret  string
	DisablePolling bool
	MetricsUser    string
	MetricsPass    string
	Logger         *slog.Logger
}

func Serve(ctx context.Context, config Config) error {
	if config.PublicURL == nil || config.PublicURL.Host == "" {
		return errors.New("public URL is required")
	}
	if (config.SpotifyID == "") != (config.SpotifySecret == "") {
		return errors.New("set both SPOTIFY_PUBLIC and SPOTIFY_SECRET")
	}
	if (config.MetricsUser == "") != (config.MetricsPass == "") {
		return errors.New("set both PROMETHEUS_USERNAME and PROMETHEUS_PASSWORD")
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	if config.Timezone == "" {
		config.Timezone = "Europe/Paris"
	}
	location, err := time.LoadLocation(config.Timezone)
	if err != nil {
		return fmt.Errorf("load TIMEZONE: %w", err)
	}
	assets, err := webAssets(config.WebDirectory)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(config.DataDirectory, 0700); err != nil {
		return fmt.Errorf("prepare data directory: %w", err)
	}
	databasePath := filepath.Join(config.DataDirectory, DatabaseName)
	release, err := storage.LockApplication(ctx, databasePath)
	if err != nil {
		return err
	}
	defer release()
	db, err := storage.Open(ctx, databasePath)
	if err != nil {
		return err
	}
	defer db.Close()

	repo := repository{db: db, timezone: config.Timezone}
	secure := config.PublicURL.Scheme == "https"
	sessions := session.NewManager(repo, secure)
	serverConfig := httpserver.Config{
		PublicURL: config.PublicURL, Repository: repo, Sessions: sessions, Assets: assets,
		Logger: config.Logger, MetricsUser: config.MetricsUser, MetricsPass: config.MetricsPass,
	}
	if config.MetricsUser != "" {
		serverConfig.Metrics = metrics(db, databasePath)
	}
	var poller *spotify.Poller
	var client *spotify.Client
	var imports *importservice.Service
	var importAPI *importrpc.Service
	if config.SpotifyID != "" {
		provider, worker, err := spotifyRuntime(ctx, config, db)
		if err != nil {
			return err
		}
		flow := oauthflow.New(provider, repo, sessions, secure, config.Logger)
		serverConfig.OAuthStart = http.HandlerFunc(flow.Start)
		serverConfig.OAuthReturn = http.HandlerFunc(flow.Callback)
		poller = worker
		client = provider.Client
		importStore := importdb.New(db)
		loadStage := func(ctx context.Context, job historyimport.Job, trackID string) (spotify.Track, []spotify.Artist, error) {
			staged, err := importStore.LoadStagedCatalog(ctx, job, trackID)
			if err != nil || staged == nil {
				return spotify.Track{}, nil, err
			}
			return staged.Track, staged.Artists, nil
		}
		imports, err = importservice.New(db, importStore, loadStage, client, config.DataDirectory, config.Logger)
		if err != nil {
			return fmt.Errorf("initialize history imports: %w", err)
		}
		importAPI = importrpc.New(imports, config.Logger)
		serverConfig.UploadImport = importAPI.Upload
	}
	serverConfig.RegisterRPC = func(rpc *connect.Server, requireUser func(context.Context) (int64, error)) {
		yourspotifyv1connect.RegisterStatisticsServiceHandler(rpc,
			statisticsrpc.New(db, requireUser, statisticsrpc.WithInstanceTimezone(location)))
		if importAPI != nil {
			importAPI.Register(rpc, requireUser)
		}
	}
	server, err := httpserver.New(serverConfig)
	if err != nil {
		return err
	}
	workers, cancel := context.WithCancel(ctx)
	var group sync.WaitGroup
	defer func() {
		cancel()
		group.Wait()
		if client != nil {
			drain, cancelDrain := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancelDrain()
			if err := client.Drain(drain); err != nil {
				config.Logger.Error("could not finish draining Spotify work", "error", err)
			}
		}
	}()
	if poller != nil {
		group.Go(func() {
			if err := poller.Run(workers); err != nil && workers.Err() == nil {
				config.Logger.Error("Spotify collector stopped", "error", err)
			}
		})
	}
	if imports != nil {
		group.Go(func() {
			if err := imports.Run(workers); err != nil && workers.Err() == nil {
				config.Logger.Error("history import worker stopped", "error", err)
			}
		})
	}
	return runhttp.Serve(ctx, config.Address, server, config.Logger)
}

func webAssets(directory string) (fs.FS, error) {
	if directory != "" {
		return os.DirFS(directory), nil
	}
	return webui.Assets()
}

type loginProvider struct{ *spotify.Client }

func (p loginProvider) ExchangeAccount(ctx context.Context, code, state, expected string) (oauthflow.Account, error) {
	grant, err := p.ExchangeCode(ctx, code, state, expected)
	if err != nil {
		return oauthflow.Account{}, loginError(err)
	}
	profile, err := p.Profile(ctx, grant.AccessToken)
	if err != nil {
		return oauthflow.Account{}, loginError(err)
	}
	return oauthflow.Account{
		SpotifyID: profile.ID, DisplayName: profile.DisplayName, AccessToken: grant.AccessToken,
		RefreshToken: grant.RefreshToken, ExpiresAt: grant.ExpiresAt,
	}, nil
}

func loginError(err error) error {
	var limited *spotify.RateLimitedError
	if errors.As(err, &limited) {
		return &oauthflow.RateLimitedError{Until: limited.Until}
	}
	return err
}

func spotifyRuntime(ctx context.Context, config Config, db *storage.Store) (loginProvider, *spotify.Poller, error) {
	persistence := spotifydb.New(db)
	queue, err := spotify.NewQueue(ctx, persistence, nil, spotify.DefaultMinDelay, config.Logger)
	if err != nil {
		return loginProvider{}, nil, err
	}
	client := spotify.NewClient(queue, persistence, spotify.OAuthConfig{
		ClientID: config.SpotifyID, ClientSecret: config.SpotifySecret,
		RedirectURL: config.PublicURL.ResolveReference(&url.URL{Path: "/oauth/spotify/callback"}).String(),
	})
	return loginProvider{client}, spotify.NewPoller(client, persistence, config.DisablePolling, config.Logger), nil
}

func metrics(db *storage.Store, databasePath string) http.Handler {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	registry.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{
		Name: "yourspotify_sqlite_writer_waits_total", Help: "SQLite transactions that waited for the writer connection.",
	}, func() float64 { return float64(db.WriterStats().WaitCount) }))
	registry.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{
		Name: "yourspotify_sqlite_writer_wait_seconds_total", Help: "Time spent waiting for the SQLite writer connection.",
	}, func() float64 { return db.WriterStats().WaitDuration.Seconds() }))
	registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "yourspotify_sqlite_wal_bytes", Help: "Size of the SQLite write-ahead log on disk.",
	}, func() float64 {
		file, err := os.Stat(databasePath + "-wal")
		if err != nil {
			return 0
		}
		return float64(file.Size())
	}))
	return promhttp.HandlerFor(registry, promhttp.HandlerOpts{})
}
