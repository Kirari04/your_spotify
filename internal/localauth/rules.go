// Package localauth implements optional username and password sign-in for
// accounts created through Spotify, admin reset links, and operator resets.
package localauth

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	MinUsernameLength = 3
	MaxUsernameLength = 32
	MinPasswordLength = 8
	// Passwords longer than this are rejected so hashing cost stays bounded.
	MaxPasswordBytes = 256
)

var (
	ErrInvalidUsername = fmt.Errorf("a username has %d to %d characters: lowercase letters, digits, dots, hyphens and underscores, starting and ending with a letter or digit", MinUsernameLength, MaxUsernameLength)
	ErrInvalidPassword = fmt.Errorf("a password has at least %d characters and at most %d bytes", MinPasswordLength, MaxPasswordBytes)
)

// NormalizeUsername trims surrounding spaces and lowercases the input, then
// checks it against the username rules. Every entry point uses it so the same
// name is accepted everywhere and compared without regard to case.
func NormalizeUsername(input string) (string, error) {
	username := strings.ToLower(strings.TrimSpace(input))
	if !validUsername(username) {
		return "", ErrInvalidUsername
	}
	return username, nil
}

func validUsername(username string) bool {
	if len(username) < MinUsernameLength || len(username) > MaxUsernameLength {
		return false
	}
	for i := 0; i < len(username); i++ {
		c := username[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '.' || c == '-' || c == '_':
			if i == 0 || i == len(username)-1 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// suggestion converts a Spotify username or display name to a candidate
// username: lower case with spaces and unsupported characters removed. It
// returns "" when nothing usable remains.
func suggestion(source string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(source) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	candidate := strings.Trim(b.String(), ".-_")
	if len(candidate) > MaxUsernameLength {
		candidate = strings.TrimRight(candidate[:MaxUsernameLength], ".-_")
	}
	if !validUsername(candidate) {
		return ""
	}
	return candidate
}

// ValidatePassword checks the password length rules. Passwords are otherwise
// used exactly as entered.
func ValidatePassword(password string) error {
	if utf8.RuneCountInString(password) < MinPasswordLength || len(password) > MaxPasswordBytes || !utf8.ValidString(password) {
		return ErrInvalidPassword
	}
	return nil
}

// Errors returned by the credential operations.
var (
	ErrInvalidCredentials = errors.New("the username or password is incorrect")
	ErrUsernameTaken      = errors.New("another account already uses this username")
	ErrUsernameRequired   = errors.New("choose a username for local sign-in")
	ErrPasswordRequired   = errors.New("set a password to turn on local sign-in")
	ErrResetLinkInvalid   = errors.New("this reset link is invalid, expired or already used")
	ErrAccountNotFound    = errors.New("account not found")
	ErrAdminRequired      = errors.New("administrator access required")
)
