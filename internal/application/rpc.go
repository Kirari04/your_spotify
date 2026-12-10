package application

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/accountrpc"
	"github.com/Kirari04/your_spotify/internal/catalogrpc"
	"github.com/Kirari04/your_spotify/internal/enrichment"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/httpserver"
	"github.com/Kirari04/your_spotify/internal/importdb"
	"github.com/Kirari04/your_spotify/internal/importrpc"
	"github.com/Kirari04/your_spotify/internal/importservice"
	"github.com/Kirari04/your_spotify/internal/insightsrpc"
	"github.com/Kirari04/your_spotify/internal/localauth"
	"github.com/Kirari04/your_spotify/internal/maintenancerpc"
	"github.com/Kirari04/your_spotify/internal/playbackrpc"
	"github.com/Kirari04/your_spotify/internal/session"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/statisticsrpc"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/updatecheck"
)

func newImports(db *storage.Store, client *spotify.Client, directory string, logger *slog.Logger) (*importservice.Service, func() uint64, error) {
	store := importdb.New(db)
	loadStage := func(ctx context.Context, job historyimport.Job, trackID string) (spotify.Track, []spotify.Artist, error) {
		staged, err := store.LoadStagedCatalog(ctx, job, trackID)
		if err != nil || staged == nil {
			return spotify.Track{}, nil, err
		}
		return staged.Track, staged.Artists, nil
	}
	service, err := importservice.New(db, store, loadStage, client, directory, logger)
	return service, store.ProcessedRows, err
}

func configureRPC(config *httpserver.Config, db *storage.Store, local *localauth.Service, location *time.Location, client *spotify.Client, imports *importservice.Service, enrichmentWorker *enrichment.Service, updates *updatecheck.Checker) {
	var importAPI *importrpc.Service
	if imports != nil {
		importAPI = importrpc.New(imports, config.Logger)
		config.UploadImport = importAPI.Upload
	}
	config.LocalLogin = local
	config.RegisterRPC = func(rpc *connect.Server, requireUser func(context.Context) (int64, error)) {
		yourspotifyv1connect.RegisterAccountServiceHandler(rpc, accountrpc.New(db, requireUser, browserSession(config.Sessions), local, config.PublicURL))
		yourspotifyv1connect.RegisterCatalogServiceHandler(rpc, catalogrpc.New(db, requireUser, config.Logger))
		statsOptions := []statisticsrpc.Option{statisticsrpc.WithInstanceTimezone(location)}
		if client != nil {
			statsOptions = append(statsOptions, statisticsrpc.WithAlbumProvider(client))
		}
		yourspotifyv1connect.RegisterStatisticsServiceHandler(rpc, statisticsrpc.New(db, requireUser, statsOptions...))
		yourspotifyv1connect.RegisterInsightsServiceHandler(rpc, insightsrpc.New(db, requireUser, location, config.Logger))
		if enrichmentWorker != nil {
			yourspotifyv1connect.RegisterMaintenanceServiceHandler(rpc, maintenancerpc.New(db, enrichmentWorker, updates, requireUser, config.Logger))
		}
		if importAPI != nil {
			importAPI.Register(rpc, requireUser)
		}
		if client != nil {
			resolveOwner := func(ctx context.Context) (string, error) {
				id, err := requireUser(ctx)
				if err != nil {
					return "", err
				}
				user, err := db.Read().GetUser(ctx, id)
				if errors.Is(err, sql.ErrNoRows) {
					return "", connect.NewError(connect.CodeUnauthenticated, "sign in to continue")
				}
				if err != nil {
					config.Logger.ErrorContext(ctx, "resolve playback account", "error", err)
					return "", connect.NewError(connect.CodeInternal, "could not load playback account")
				}
				return user.SpotifyID, nil
			}
			yourspotifyv1connect.RegisterPlaybackServiceHandler(rpc, playbackrpc.New(client, resolveOwner))
		}
	}
}

// browserSession reads the session cookie digest of the call's browser request.
func browserSession(sessions *session.Manager) func(context.Context) ([32]byte, bool) {
	return func(ctx context.Context) ([32]byte, bool) {
		request := httpserver.BrowserRequest(ctx)
		if request == nil || sessions == nil {
			return [32]byte{}, false
		}
		return sessions.Digest(request)
	}
}
