package httpserver

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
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
	"connectrpc.com/validate"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/localauth"
	"github.com/Kirari04/your_spotify/internal/session"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var ErrUserNotFound = errors.New("user not found")

// Repository reads app-facing data without exposing Spotify credentials.
type Repository interface {
	// SessionUser returns ErrUserNotFound if the account was deleted.
	SessionUser(ctx context.Context, id int64) (User, error)
	History(ctx context.Context, query HistoryQuery) (HistoryPage, error)
	// SetListensRemoved only changes rows owned by userID.
	SetListensRemoved(ctx context.Context, userID int64, ids []int64, removed bool) error
}

type User struct {
	ID                    int64
	DisplayName           string
	Admin                 bool
	Timezone              string
	SpotifyReauthRequired bool
	DateFormat            string
	WeekStartsOn          uint32
	SpotifyBlockedUntil   time.Time
	SpotifyAuthorizedAt   time.Time
	// ImageURL is the Spotify profile picture, or empty when there is none.
	ImageURL string
}

type Config struct {
	PublicURL   *url.URL
	Repository  Repository
	Sessions    *session.Manager
	Assets      fs.FS
	OAuthStart  http.Handler
	OAuthReturn http.Handler
	Metrics     http.Handler
	MetricsUser string
	MetricsPass string
	// RegisterRPC mounts additional services with the same session check.
	RegisterRPC  func(*connect.Server, func(context.Context) (int64, error))
	UploadImport func(http.ResponseWriter, *http.Request, int64)
	// LocalLogin enables username and password sign-in and reset links.
	LocalLogin LocalLogin
	Logger     *slog.Logger
}

// LocalLogin checks local credentials and applies reset links. It returns the
// localauth errors.
type LocalLogin interface {
	SignIn(ctx context.Context, username, password string, session *localauth.BrowserSession) (int64, error)
	InspectReset(ctx context.Context, token string) (localauth.ResetAccount, error)
	Reset(ctx context.Context, token, username, password string) (string, error)
}

type requestContextKey struct{}

type api struct {
	repo                  Repository
	sessions              *session.Manager
	local                 LocalLogin
	logger                *slog.Logger
	spotifyOAuthAvailable bool
}

func New(config Config) (http.Handler, error) {
	if config.PublicURL == nil || config.PublicURL.Host == "" ||
		(config.PublicURL.Scheme != "http" && config.PublicURL.Scheme != "https") {
		return nil, errors.New("HTTP server requires an HTTP or HTTPS public URL")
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

	a := &api{
		repo: config.Repository, sessions: config.Sessions, logger: config.Logger, local: config.LocalLogin,
		spotifyOAuthAvailable: config.OAuthStart != nil && config.OAuthReturn != nil,
	}
	rpc := connect.NewServer(validate.NewServerInterceptor())
	yourspotifyv1connect.RegisterSessionServiceHandler(rpc, a)
	yourspotifyv1connect.RegisterHistoryServiceHandler(rpc, a)
	if config.RegisterRPC != nil {
		config.RegisterRPC(rpc, a.requireUser)
	}
	mux := http.NewServeMux()
	connecthttp.Mount(mux, rpc, connecthttp.WithReadMaxBytes(1<<20))

	e := echo.New()
	e.Logger = config.Logger
	e.Use(middleware.Recover())
	e.GET("/healthz", func(c *echo.Context) error { return c.NoContent(http.StatusOK) })
	e.GET("/oauth/spotify", optionalHandler(config.OAuthStart, http.StatusServiceUnavailable))
	e.GET("/oauth/spotify/callback", optionalHandler(config.OAuthReturn, http.StatusServiceUnavailable))
	e.GET("/metrics", metricsHandler(config))
	if config.UploadImport != nil {
		upload := echo.WrapHandler(rpcBoundary(config.PublicURL, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			owner, err := a.requireUser(r.Context())
			if err != nil {
				status := http.StatusInternalServerError
				if connect.CodeOf(err) == connect.CodeUnauthenticated {
					status = http.StatusUnauthorized
					if a.sessions.HasCookie(r) {
						http.SetCookie(w, a.sessions.ClearCookie())
					}
				}
				http.Error(w, http.StatusText(status), status)
				return
			}
			config.UploadImport(w, r, owner)
		})))
		e.POST("/api/history-import/upload", upload)
		e.GET("/api/history-import/upload", upload)
		e.HEAD("/api/history-import/upload/tus/:import/:file", upload)
		e.PATCH("/api/history-import/upload/tus/:import/:file", upload)
	}
	e.Any("/api", echo.WrapHandler(rpcBoundary(config.PublicURL, http.NotFoundHandler())))
	e.Any("/api/*", echo.WrapHandler(rpcBoundary(config.PublicURL, http.StripPrefix("/api", mux))))
	e.GET("/*", echo.WrapHandler(shell))
	e.HEAD("/*", echo.WrapHandler(shell))
	return e, nil
}

func metricsHandler(config Config) echo.HandlerFunc {
	if config.Metrics == nil || config.MetricsUser == "" || config.MetricsPass == "" {
		return optionalHandler(nil, http.StatusNotFound)
	}
	userHash := sha256.Sum256([]byte(config.MetricsUser))
	passHash := sha256.Sum256([]byte(config.MetricsPass))
	return func(c *echo.Context) error {
		user, pass, ok := c.Request().BasicAuth()
		actualUser := sha256.Sum256([]byte(user))
		actualPass := sha256.Sum256([]byte(pass))
		matches := subtle.ConstantTimeCompare(userHash[:], actualUser[:]) & subtle.ConstantTimeCompare(passHash[:], actualPass[:])
		if !ok || matches != 1 {
			c.Response().Header().Set("WWW-Authenticate", `Basic realm="YourSpotify metrics"`)
			return c.NoContent(http.StatusUnauthorized)
		}
		config.Metrics.ServeHTTP(c.Response(), c.Request())
		return nil
	}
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
			origin := r.Header.Get("Origin")
			site := r.Header.Get("Sec-Fetch-Site")
			if (origin != "" && !sameOrigin(origin, publicURL)) ||
				(origin == "" && site != "" && site != "same-origin" && site != "none") {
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
		first, _, _ := strings.Cut(name, "/")
		switch first {
		case "api", "healthz", "metrics", "oauth":
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(assets, name); err == nil && info.Mode().IsRegular() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
			if first == "assets" || (first == name && path.Ext(name) != "") {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' https: data:; frame-ancestors 'none'; object-src 'none'; base-uri 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Length", strconv.Itoa(len(index)))
		if r.Method != http.MethodHead {
			_, _ = w.Write(index)
		}
	}), nil
}

// BrowserRequest returns the HTTP request behind a Connect call on the
// same-origin /api handler, or nil outside one.
func BrowserRequest(ctx context.Context) *http.Request {
	return browserRequest(ctx)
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
	if id == 0 && a.sessions.HasCookie(request) {
		setResponseCookie(ctx, a.sessions.ClearCookie())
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

func (a *api) GetSession(ctx context.Context, _ *yourspotifyv1.GetSessionRequest) (*yourspotifyv1.GetSessionResponse, error) {
	id, err := a.userID(ctx)
	if err != nil {
		return nil, err
	}
	if id == 0 {
		return &yourspotifyv1.GetSessionResponse{}, nil
	}
	user, err := a.repo.SessionUser(ctx, id)
	if errors.Is(err, ErrUserNotFound) {
		setResponseCookie(ctx, a.sessions.ClearCookie())
		return &yourspotifyv1.GetSessionResponse{}, nil
	}
	if err != nil {
		return nil, a.internalError(ctx, "load signed-in user", err)
	}
	response := &yourspotifyv1.SessionUser{
		Id: strconv.FormatInt(user.ID, 10), DisplayName: user.DisplayName, Admin: user.Admin,
		Timezone: user.Timezone, SpotifyReauthRequired: user.SpotifyReauthRequired,
		DateFormat: user.DateFormat, WeekStartsOn: &user.WeekStartsOn,
		SpotifyOauthAvailable: a.spotifyOAuthAvailable, ImageUrl: user.ImageURL,
	}
	if !user.SpotifyBlockedUntil.IsZero() {
		response.SpotifyBlockedUntil = timestamppb.New(user.SpotifyBlockedUntil)
	}
	if authorized := timestamppb.New(user.SpotifyAuthorizedAt); !user.SpotifyAuthorizedAt.IsZero() && authorized.IsValid() {
		response.SpotifyAuthorizedAt = authorized
	}
	return &yourspotifyv1.GetSessionResponse{User: response}, nil
}

func (a *api) Logout(ctx context.Context, _ *yourspotifyv1.LogoutRequest) (*yourspotifyv1.LogoutResponse, error) {
	request := browserRequest(ctx)
	if request == nil {
		return &yourspotifyv1.LogoutResponse{}, nil
	}
	cookie, err := a.sessions.Revoke(ctx, request)
	if err != nil {
		return nil, a.internalError(ctx, "revoke session", err)
	}
	setResponseCookie(ctx, cookie)
	return &yourspotifyv1.LogoutResponse{}, nil
}

func setResponseCookie(ctx context.Context, cookie *http.Cookie) {
	if call, ok := connect.CallInfoForServerContext(ctx); ok {
		call.ResponseHeader().Add("Set-Cookie", cookie.String())
	}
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
