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

	"github.com/Kirari04/your_spotify/internal/enrichment"
	"github.com/Kirari04/your_spotify/internal/httpserver"
	"github.com/Kirari04/your_spotify/internal/importservice"
	"github.com/Kirari04/your_spotify/internal/localauth"
	"github.com/Kirari04/your_spotify/internal/migrationdb"
	"github.com/Kirari04/your_spotify/internal/oauthflow"
	"github.com/Kirari04/your_spotify/internal/runhttp"
	"github.com/Kirari04/your_spotify/internal/session"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/updatecheck"
	"github.com/Kirari04/your_spotify/internal/webui"
)

const DatabaseName = "yourspotify.sqlite"

type Config struct {
	DataDirectory      string
	Address            string
	PublicURL          *url.URL
	Timezone           string
	WebDirectory       string
	SpotifyID          string
	SpotifySecret      string
	DisablePolling     bool
	DisableMusicBrainz bool
	DisableUpdateCheck bool
	MetricsUser        string
	MetricsPass        string
	Logger             *slog.Logger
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
	if err := migrationdb.CheckReady(ctx, db); err != nil {
		return fmt.Errorf("check SQLite migration readiness: %w", err)
	}

	repo := repository{db: db, timezone: config.Timezone}
	secure := config.PublicURL.Scheme == "https"
	sessions := session.NewManager(repo, secure)
	serverConfig := httpserver.Config{
		PublicURL: config.PublicURL, Repository: repo, Sessions: sessions, Assets: assets,
		Logger: config.Logger, MetricsUser: config.MetricsUser, MetricsPass: config.MetricsPass,
	}
	var poller *spotify.Poller
	var client *spotify.Client
	var imports *importservice.Service
	var importRows func() uint64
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
		imports, importRows, err = newImports(db, client, config.DataDirectory, config.Logger)
		if err != nil {
			return fmt.Errorf("initialize history imports: %w", err)
		}
	}
	var isrcClient enrichment.ISRCClient
	if client != nil {
		isrcClient = client
	}
	var musicBrainz *enrichment.MusicBrainzClient
	if !config.DisableMusicBrainz {
		musicBrainz = enrichment.NewMusicBrainzClient(nil, "")
	}
	var importsActive func() bool
	if imports != nil {
		importsActive = imports.HasActiveClaims
	}
	enrichmentWorker := enrichment.New(db, isrcClient, musicBrainz, config.Logger, importsActive)
	var metrics *runtimeMetrics
	if config.MetricsUser != "" {
		metrics = newRuntimeMetrics(db, importRows)
		serverConfig.Metrics = metrics.handler
	}
	var updates *updatecheck.Checker
	if !config.DisableUpdateCheck {
		updates = updatecheck.New(nil, updatecheck.LatestReleaseURL, config.Logger)
	}
	configureRPC(&serverConfig, db, localauth.New(db), location, client, imports, enrichmentWorker, updates)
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
	if metrics != nil {
		group.Go(func() { metrics.observeCheckpoints(workers, db) })
	}
	group.Go(func() { pruneExpiredState(workers, db, config.Logger) })
	group.Go(func() {
		if err := enrichmentWorker.Run(workers); err != nil && workers.Err() == nil {
			config.Logger.Error("catalog enrichment stopped", "error", err)
		}
	})
	if updates != nil {
		group.Go(func() { updates.Run(workers) })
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
		ImageURL: spotify.ProfileImage(profile.Images, spotify.ProfileImageSize),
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
	poller := spotify.NewPoller(client, persistence, config.DisablePolling, config.Logger).RefreshProfiles(client, persistence)
	return loginProvider{client}, poller, nil
}
