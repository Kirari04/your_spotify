package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/Kirari04/your_spotify/internal/application"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/spf13/cobra"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := rootCommand().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func rootCommand() *cobra.Command {
	var dataDirectory string
	root := &cobra.Command{
		Use: "yourspotify", Short: "Self-hosted Spotify listening statistics",
		SilenceUsage: true, SilenceErrors: true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&dataDirectory, "data-dir", envDefault("DATA_DIR", "/data"), "Directory for SQLite and retained history uploads")
	root.AddCommand(serveCommand(&dataDirectory), backupCommand(&dataDirectory), migrateMongoCommand(&dataDirectory),
		resetPasswordCommand(&dataDirectory))
	return root
}

func serveCommand(dataDirectory *string) *cobra.Command {
	var publicAddress string
	config := application.Config{}
	command := &cobra.Command{
		Use: "serve", Short: "Serve the app, API, and Spotify collector", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			publicURL, err := url.Parse(publicAddress)
			if err != nil || publicURL.Hostname() == "" || publicURL.User != nil ||
				(publicURL.Scheme != "http" && publicURL.Scheme != "https") ||
				(publicURL.Path != "" && publicURL.Path != "/") || publicURL.RawQuery != "" || publicURL.Fragment != "" {
				return errors.New("PUBLIC_URL must be an HTTP or HTTPS origin")
			}
			disabled, err := strconv.ParseBool(envDefault("DISABLE_POLLING", "false"))
			if err != nil {
				return errors.New("DISABLE_POLLING must be true or false")
			}
			disableMusicBrainz, err := strconv.ParseBool(envDefault("DISABLE_MUSICBRAINZ", "false"))
			if err != nil {
				return errors.New("DISABLE_MUSICBRAINZ must be true or false")
			}
			disableUpdateCheck, err := strconv.ParseBool(envDefault("DISABLE_UPDATE_CHECK", "false"))
			if err != nil {
				return errors.New("DISABLE_UPDATE_CHECK must be true or false")
			}
			config.DataDirectory = *dataDirectory
			config.PublicURL = publicURL
			config.Timezone = os.Getenv("TIMEZONE")
			config.SpotifyID = os.Getenv("SPOTIFY_PUBLIC")
			config.SpotifySecret = os.Getenv("SPOTIFY_SECRET")
			config.DisablePolling = disabled
			config.DisableMusicBrainz = disableMusicBrainz
			config.DisableUpdateCheck = disableUpdateCheck
			config.MetricsUser = os.Getenv("PROMETHEUS_USERNAME")
			config.MetricsPass = os.Getenv("PROMETHEUS_PASSWORD")
			config.Logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
			return application.Serve(cmd.Context(), config)
		},
	}
	command.Flags().StringVar(&config.Address, "listen", envDefault("LISTEN_ADDR", ":8080"), "HTTP listen address")
	command.Flags().StringVar(&publicAddress, "public-url", envDefault("PUBLIC_URL", "http://127.0.0.1:8080"), "Public HTTP origin used by Spotify and the browser")
	command.Flags().StringVar(&config.WebDirectory, "web-dir", "", "Serve a locally built Vue asset directory for development")
	return command
}

func backupCommand(dataDirectory *string) *cobra.Command {
	return &cobra.Command{
		Use: "backup DESTINATION", Short: "Create a consistent SQLite backup", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return storage.BackupFile(cmd.Context(), filepath.Join(*dataDirectory, application.DatabaseName), args[0])
		},
	}
}

func envDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
