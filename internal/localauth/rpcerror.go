package localauth

import (
	"errors"
	"fmt"
	"math"

	"connectrpc.com/connect/v2"
)

// RPCError converts the package's errors to Connect errors with messages for
// the browser. It returns nil for other errors.
func RPCError(err error) *connect.Error {
	var throttled *ThrottledError
	switch {
	case errors.As(err, &throttled):
		minutes := int(math.Ceil(throttled.RetryAfter.Minutes()))
		unit := "minutes"
		if minutes == 1 {
			unit = "minute"
		}
		return connect.NewError(connect.CodeResourceExhausted,
			fmt.Sprintf("Too many failed sign-in attempts. Try again in %d %s.", minutes, unit))
	case errors.Is(err, ErrInvalidCredentials):
		return connect.NewError(connect.CodeUnauthenticated, "The username or password is incorrect.")
	case errors.Is(err, ErrResetLinkInvalid):
		return connect.NewError(connect.CodeNotFound, "This reset link is invalid, expired or already used. Ask an admin for a new one.")
	case errors.Is(err, ErrUsernameTaken):
		return connect.NewError(connect.CodeAlreadyExists, "Another account already uses this username.")
	case errors.Is(err, ErrAccountNotFound):
		return connect.NewError(connect.CodeNotFound, "Account not found.")
	case errors.Is(err, ErrAdminRequired):
		return connect.NewError(connect.CodePermissionDenied, "administrator access required")
	case errors.Is(err, ErrInvalidUsername), errors.Is(err, ErrInvalidPassword),
		errors.Is(err, ErrUsernameRequired), errors.Is(err, ErrPasswordRequired):
		return connect.NewError(connect.CodeInvalidArgument, sentence(err.Error()))
	}
	return nil
}

func sentence(message string) string {
	if message != "" && message[0] >= 'a' && message[0] <= 'z' {
		message = string(message[0]-'a'+'A') + message[1:]
	}
	return message + "."
}
