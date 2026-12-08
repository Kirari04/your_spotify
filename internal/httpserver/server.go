package httpserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/session"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"google.golang.org/protobuf/types/known/emptypb"
)

// Repository reads app-facing data without exposing Spotify credentials.
type Repository interface {
	SessionUser(ctx context.Context, id int64) (User, error)
	// History returns up to query.Limit+1 rows, newest first.
	History(ctx context.Context, query HistoryQuery) ([]Listen, error)
	// SetListensRemoved only changes rows owned by userID.
	SetListensRemoved(ctx context.Context, userID int64, ids []int64, removed bool) error
}

type User struct {
	ID                    int64
	DisplayName           string
	Admin                 bool
	Timezone              string
	SpotifyReauthRequired bool
}

type Config struct {
	PublicURL   *url.URL
	Repository  Repository
	Sessions    *session.Manager
	Assets      fs.FS
	OAuthStart  http.Handler
	OAuthReturn http.Handler
	Metrics     http.Handler
	Logger      *slog.Logger
}

type requestContextKey struct{}

type api struct {
	repo     Repository
	sessions *session.Manager
	logger   *slog.Logger
}

func New(config Config) (http.Handler, error) {
	if config.PublicURL == nil || config.PublicURL.Host == "" {
		return nil, errors.New("HTTP server requires a public URL")
	}
	if config.Repository == nil || config.Sessions == nil || config.Assets == nil {
		return nil, errors.New("HTTP server requires a repository, sessions, and built web assets")
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	shell, err := uiHandler(config.Assets)
	if err != nil {
		return nil, err
	}

	a := &api{repo: config.Repository, sessions: config.Sessions, logger: config.Logger}
	rpc := connect.NewServer()
	yourspotifyv1connect.RegisterSessionServiceHandler(rpc, a)
	yourspotifyv1connect.RegisterHistoryServiceHandler(rpc, a)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, rpc, connecthttp.WithReadMaxBytes(1<<20))

	e := echo.New()
	e.Logger = config.Logger
	e.Use(middleware.Recover())
	e.GET("/healthz", func(c *echo.Context) error { return c.NoContent(http.StatusOK) })
	e.GET("/oauth/spotify", optionalHandler(config.OAuthStart, http.StatusServiceUnavailable))
	e.GET("/oauth/spotify/callback", optionalHandler(config.OAuthReturn, http.StatusServiceUnavailable))
	e.GET("/metrics", optionalHandler(config.Metrics, http.StatusNotFound))
	e.Any("/api", echo.WrapHandler(http.NotFoundHandler()))
	e.Any("/api/*", echo.WrapHandler(rpcBoundary(config.PublicURL, http.StripPrefix("/api", mux))))
	e.GET("/*", echo.WrapHandler(shell))
	e.HEAD("/*", echo.WrapHandler(shell))
	return e, nil
}

func optionalHandler(handler http.Handler, status int) echo.HandlerFunc {
	if handler != nil {
		return echo.WrapHandler(handler)
	}
	return func(c *echo.Context) error { return c.NoContent(status) }
}

func rpcBoundary(publicURL *url.URL, handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if origin := r.Header.Get("Origin"); origin != "" && !sameOrigin(origin, publicURL) {
				http.Error(w, "origin not allowed", http.StatusForbidden)
				return
			}
		}
		ctx := context.WithValue(r.Context(), requestContextKey{}, r)
		handler.ServeHTTP(w, r.WithContext(ctx))
	})
}

func sameOrigin(origin string, publicURL *url.URL) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	return parsed.Scheme == publicURL.Scheme && strings.EqualFold(parsed.Hostname(), publicURL.Hostname()) &&
		originPort(parsed) == originPort(publicURL)
}

func originPort(origin *url.URL) string {
	if port := origin.Port(); port != "" {
		return port
	}
	if origin.Scheme == "https" {
		return "443"
	}
	return "80"
}

func uiHandler(assets fs.FS) (http.Handler, error) {
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		return nil, fmt.Errorf("load web entry point: %w", err)
	}
	files := http.FileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(assets, name); err == nil && info.Mode().IsRegular() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
			if path.Ext(name) != "" || strings.HasPrefix(name, "assets/") || name == "assets" {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Length", strconv.Itoa(len(index)))
		if r.Method != http.MethodHead {
			_, _ = w.Write(index)
		}
	}), nil
}

func browserRequest(ctx context.Context) *http.Request {
	request, _ := ctx.Value(requestContextKey{}).(*http.Request)
	return request
}

func (a *api) userID(ctx context.Context) (int64, error) {
	request := browserRequest(ctx)
	if request == nil {
		return 0, nil
	}
	id, err := a.sessions.UserID(ctx, request, time.Now())
	if err != nil {
		return 0, a.internalError(ctx, "read session", err)
	}
	return id, nil
}

func (a *api) requireUser(ctx context.Context) (int64, error) {
	id, err := a.userID(ctx)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, connect.NewError(connect.CodeUnauthenticated, "sign in to continue")
	}
	return id, nil
}

func (a *api) GetSession(ctx context.Context, _ *emptypb.Empty) (*yourspotifyv1.GetSessionResponse, error) {
	id, err := a.userID(ctx)
	if err != nil {
		return nil, err
	}
	if id == 0 {
		return &yourspotifyv1.GetSessionResponse{}, nil
	}
	user, err := a.repo.SessionUser(ctx, id)
	if err != nil {
		return nil, a.internalError(ctx, "load signed-in user", err)
	}
	return &yourspotifyv1.GetSessionResponse{User: &yourspotifyv1.SessionUser{
		Id: strconv.FormatInt(user.ID, 10), DisplayName: user.DisplayName, Admin: user.Admin,
		Timezone: user.Timezone, SpotifyReauthRequired: user.SpotifyReauthRequired,
	}}, nil
}

func (a *api) Logout(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	request := browserRequest(ctx)
	if request == nil {
		return &emptypb.Empty{}, nil
	}
	cookie, err := a.sessions.Revoke(ctx, request)
	if err != nil {
		return nil, a.internalError(ctx, "revoke session", err)
	}
	if call, ok := connect.CallInfoForServerContext(ctx); ok {
		call.ResponseHeader().Add("Set-Cookie", cookie.String())
	}
	return &emptypb.Empty{}, nil
}

func (a *api) internalError(ctx context.Context, operation string, err error) error {
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, context.Canceled.Error())
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded.Error())
	}
	a.logger.ErrorContext(ctx, operation, "error", err)
	return connect.NewError(connect.CodeInternal, "the server could not complete the request")
}
