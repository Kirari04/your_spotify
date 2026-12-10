package accountrpc

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/localauth"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type service struct {
	db          *storage.Store
	requireUser func(context.Context) (int64, error)
	session     func(context.Context) ([32]byte, bool)
	local       *localauth.Service
	publicURL   *url.URL
}

// New takes the server's cookie-session authenticator. It must return the
// signed-in account's SQLite ID and exclude share-link guests. session returns
// the digest of the browser session behind a call; credential changes check
// it is still valid when they commit. Reset links start with publicURL.
func New(db *storage.Store, requireUser func(context.Context) (int64, error), session func(context.Context) ([32]byte, bool), local *localauth.Service, publicURL *url.URL) yourspotifyv1connect.AccountServiceHandler {
	return &service{db: db, requireUser: requireUser, session: session, local: local, publicURL: publicURL}
}

func (s *service) owner(ctx context.Context) (int64, error) {
	id, err := s.requireUser(ctx)
	if err != nil {
		return 0, rpcError(ctx, err)
	}
	if id <= 0 {
		return 0, signInRequired()
	}
	return id, nil
}

func (s *service) ChangeDisplayName(ctx context.Context, req *v1.ChangeDisplayNameRequest) (*v1.ChangeDisplayNameResponse, error) {
	id, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	name := req.GetDisplayName()
	// Match the old API's length bounds, which count UTF-16 code units.
	length := len(utf16.Encode([]rune(name)))
	if length < 2 || length > 64 || strings.TrimSpace(name) == "" || !utf8.ValidString(name) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "display_name must be nonblank and contain 2 to 64 UTF-16 code units")
	}
	var saved string
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		var err error
		saved, err = tx.RenameAccount(ctx, storedb.RenameAccountParams{ID: id, DisplayName: name})
		return err
	})
	if err != nil {
		return nil, ownerError(ctx, err)
	}
	return &v1.ChangeDisplayNameResponse{DisplayName: saved}, nil
}

func (s *service) ManageShareLink(ctx context.Context, req *v1.ManageShareLinkRequest) (*v1.ManageShareLinkResponse, error) {
	id, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	var token sql.NullString
	switch req.GetAction() {
	case v1.ManageShareLinkRequest_ACTION_ROTATE:
		token = sql.NullString{String: rand.Text(), Valid: true}
	case v1.ManageShareLinkRequest_ACTION_REVOKE:
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "action must be rotate or revoke")
	}
	var saved sql.NullString
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		var err error
		saved, err = tx.UpdateAccountShareToken(ctx, storedb.UpdateAccountShareTokenParams{ID: id, ShareToken: token})
		return err
	})
	if err != nil {
		return nil, ownerError(ctx, err)
	}
	return &v1.ManageShareLinkResponse{ShareToken: saved.String}, nil
}

func signInRequired() error {
	return connect.NewError(connect.CodeUnauthenticated, "sign in to continue")
}

func ownerError(ctx context.Context, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return signInRequired()
	}
	return rpcError(ctx, err)
}

func rpcError(ctx context.Context, err error) error {
	var rpcErr *connect.Error
	switch {
	case errors.As(err, &rpcErr):
		return rpcErr
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	default:
		slog.ErrorContext(ctx, "account service storage or authentication failure", "error", err)
		return connect.NewError(connect.CodeInternal, "account operation failed")
	}
}
