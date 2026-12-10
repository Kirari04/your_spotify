package httpserver

import (
	"context"
	"time"

	"connectrpc.com/connect/v2"
	yourspotifyv1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/localauth"
)

// SignIn creates the same browser session as a Spotify sign-in. It does not
// contact Spotify, so it works while Spotify blocks the server.
func (a *api) SignIn(ctx context.Context, req *yourspotifyv1.SignInRequest) (*yourspotifyv1.SignInResponse, error) {
	if a.local == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, "local sign-in is unavailable")
	}
	request := browserRequest(ctx)
	if request == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "sign in from the browser")
	}
	id, err := a.local.Authenticate(ctx, req.GetUsername(), req.GetPassword())
	if err != nil {
		return nil, a.localError(ctx, "check local sign-in", err)
	}
	// Rotate the browser session on sign-in, including when switching accounts.
	if _, err := a.sessions.Revoke(ctx, request); err != nil {
		return nil, a.internalError(ctx, "revoke previous browser session", err)
	}
	cookie, err := a.sessions.Issue(ctx, id, time.Now())
	if err != nil {
		return nil, a.internalError(ctx, "issue browser session", err)
	}
	setResponseCookie(ctx, cookie)
	return &yourspotifyv1.SignInResponse{}, nil
}

func (a *api) GetPasswordReset(ctx context.Context, req *yourspotifyv1.GetPasswordResetRequest) (*yourspotifyv1.GetPasswordResetResponse, error) {
	if a.local == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, "password reset is unavailable")
	}
	account, err := a.local.InspectReset(ctx, req.GetToken())
	if err != nil {
		return nil, a.localError(ctx, "read password reset", err)
	}
	return &yourspotifyv1.GetPasswordResetResponse{
		DisplayName: account.DisplayName, Username: account.Username, SuggestedUsername: account.Suggested,
	}, nil
}

func (a *api) ResetPassword(ctx context.Context, req *yourspotifyv1.ResetPasswordRequest) (*yourspotifyv1.ResetPasswordResponse, error) {
	if a.local == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, "password reset is unavailable")
	}
	username, err := a.local.Reset(ctx, req.GetToken(), req.GetUsername(), req.GetPassword())
	if err != nil {
		return nil, a.localError(ctx, "reset password", err)
	}
	// The reset revoked every session of the account, possibly this browser's.
	if request := browserRequest(ctx); request != nil && a.sessions.HasCookie(request) {
		if id, err := a.sessions.UserID(ctx, request, time.Now()); err == nil && id == 0 {
			setResponseCookie(ctx, a.sessions.ClearCookie())
		}
	}
	return &yourspotifyv1.ResetPasswordResponse{Username: username}, nil
}

func (a *api) localError(ctx context.Context, operation string, err error) error {
	if rpcErr := localauth.RPCError(err); rpcErr != nil {
		return rpcErr
	}
	return a.internalError(ctx, operation, err)
}
