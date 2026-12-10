package accountrpc

import (
	"context"
	"errors"
	"net/url"
	"strconv"

	"connectrpc.com/connect/v2"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/localauth"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (s *service) GetLocalLogin(ctx context.Context, _ *v1.GetLocalLoginRequest) (*v1.GetLocalLoginResponse, error) {
	id, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	status, err := s.local.Status(ctx, id)
	if err != nil {
		return nil, localError(ctx, err)
	}
	return &v1.GetLocalLoginResponse{Username: status.Username, SuggestedUsername: status.Suggested}, nil
}

func (s *service) SetLocalLogin(ctx context.Context, req *v1.SetLocalLoginRequest) (*v1.SetLocalLoginResponse, error) {
	id, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	session, ok := s.session(ctx)
	if !ok {
		return nil, signInRequired()
	}
	username, err := s.local.SetOwn(ctx, id, session, req.GetUsername(), req.GetPassword())
	if err != nil {
		return nil, localError(ctx, err)
	}
	return &v1.SetLocalLoginResponse{Username: username}, nil
}

func (s *service) CreatePasswordResetLink(ctx context.Context, req *v1.CreatePasswordResetLinkRequest) (*v1.CreatePasswordResetLinkResponse, error) {
	if _, err := s.owner(ctx); err != nil {
		return nil, err
	}
	session, ok := s.session(ctx)
	if !ok {
		return nil, signInRequired()
	}
	target, err := strconv.ParseInt(req.GetId(), 10, 64)
	if err != nil || target <= 0 || strconv.FormatInt(target, 10) != req.GetId() {
		return nil, connect.NewError(connect.CodeInvalidArgument, "id must be a positive decimal account ID")
	}
	token, expires, err := s.local.CreateResetLink(ctx, session, target)
	if errors.Is(err, localauth.ErrAccountNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, "account not found")
	}
	if err != nil {
		return nil, localError(ctx, err)
	}
	// The token travels in the fragment, which browsers do not send to the
	// server, so it stays out of request logs and Referer headers.
	link := s.publicURL.ResolveReference(&url.URL{Path: "/reset-password", Fragment: token})
	return &v1.CreatePasswordResetLinkResponse{Url: link.String(), ExpiresAt: timestamppb.New(expires)}, nil
}

func localError(ctx context.Context, err error) error {
	if errors.Is(err, localauth.ErrAccountNotFound) {
		return signInRequired()
	}
	if errors.Is(err, localauth.ErrAdminRequired) {
		return adminRequired()
	}
	if rpcErr := localauth.RPCError(err); rpcErr != nil {
		return rpcErr
	}
	return rpcError(ctx, err)
}
