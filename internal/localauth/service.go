package localauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ResetLinkLifetime is how long an admin's reset link stays valid.
const ResetLinkLifetime = time.Hour

const (
	resetTokenBytes = 32
	// Argon2id hashes use 19 MiB each. Limit how many run at once.
	concurrentHashes = 2
)

// ThrottledError is returned when a username has too many recent failures.
type ThrottledError struct{ RetryAfter time.Duration }

func (e *ThrottledError) Error() string {
	return fmt.Sprintf("too many failed sign-in attempts; try again in %s", e.RetryAfter.Round(time.Second))
}

type Service struct {
	db       *storage.Store
	throttle *throttle
	hashing  chan struct{}
	params   hashParams
	now      func() time.Time
	// afterVerify runs between the password check and the session write.
	// Tests use it to commit a concurrent change at that point.
	afterVerify func()

	dummyOnce sync.Once
	dummy     string
}

func New(db *storage.Store) *Service {
	return &Service{
		db: db, throttle: newThrottle(), hashing: make(chan struct{}, concurrentHashes),
		params: defaultParams, now: time.Now,
	}
}

// Status describes an account's local sign-in for its owner.
type Status struct {
	// Username is empty until local sign-in is set up.
	Username string
	// Suggested is a free username derived from the Spotify username or the
	// display name, or empty when neither gives one.
	Suggested string
}

// Account summarizes an account for operator tools.
type Account struct {
	ID          int64
	DisplayName string
	SpotifyID   string
	Admin       bool
	Username    string
}

// ResetAccount describes the account a reset link belongs to.
type ResetAccount struct {
	DisplayName string
	Username    string
	Suggested   string
}

func (s *Service) Status(ctx context.Context, userID int64) (Status, error) {
	q := s.db.Read()
	user, err := q.GetUser(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return Status{}, ErrAccountNotFound
	}
	if err != nil {
		return Status{}, err
	}
	credentials, err := q.GetLocalCredentials(ctx, userID)
	if err == nil {
		return Status{Username: credentials.Username}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Status{}, err
	}
	suggested, err := suggest(ctx, q, user)
	return Status{Suggested: suggested}, err
}

// Suggest returns a free username for an account without one, preferring the
// stored Spotify username and falling back to the display name.
func (s *Service) Suggest(ctx context.Context, userID int64) (string, error) {
	status, err := s.Status(ctx, userID)
	return status.Suggested, err
}

func suggest(ctx context.Context, q *storedb.Queries, user storedb.User) (string, error) {
	candidate := suggestion(user.SpotifyID)
	if candidate == "" {
		candidate = suggestion(user.DisplayName)
	}
	if candidate == "" {
		return "", nil
	}
	owner, err := q.GetLocalCredentialsByUsername(ctx, candidate)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner.UserID == user.ID) {
		return candidate, nil
	}
	return "", err
}

// Accounts lists every account with its local username for operator tools.
func (s *Service) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.Read().ListLocalLoginAccounts(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]Account, 0, len(rows))
	for _, row := range rows {
		accounts = append(accounts, Account{
			ID: row.ID, DisplayName: row.DisplayName, SpotifyID: row.SpotifyID, Admin: row.Admin, Username: row.Username,
		})
	}
	return accounts, nil
}

// BrowserSession is the browser session a successful sign-in stores.
type BrowserSession struct {
	Digest  [32]byte
	Expires time.Time
	// Replaces is the digest of the browser's previous session, if it sent one.
	Replaces *[32]byte
}

// Authenticate checks a username and password and returns the account ID.
// Unknown usernames and wrong passwords both return ErrInvalidCredentials.
func (s *Service) Authenticate(ctx context.Context, input, password string) (int64, error) {
	return s.SignIn(ctx, input, password, nil)
}

// SignIn checks a username and password like Authenticate and, when session
// is not nil, stores it in place of the browser's previous session. The
// password is checked outside the write transaction; the transaction then
// confirms the credentials are unchanged before storing the session, so a
// sign-in that races a password change or reset cannot outlive it.
func (s *Service) SignIn(ctx context.Context, input, password string, session *BrowserSession) (int64, error) {
	username, err := NormalizeUsername(input)
	if err != nil || len(password) > MaxPasswordBytes {
		return 0, ErrInvalidCredentials
	}
	verified, err := s.verify(ctx, username, password)
	if err != nil {
		return 0, err
	}
	if s.afterVerify != nil {
		s.afterVerify()
	}
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := tx.GetLocalCredentials(ctx, verified.UserID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidCredentials
		}
		if err != nil {
			return err
		}
		if current.Username != verified.Username || current.PasswordHash != verified.PasswordHash {
			return ErrInvalidCredentials
		}
		if session == nil {
			return nil
		}
		if session.Replaces != nil {
			if err := tx.DeleteSession(ctx, session.Replaces[:]); err != nil {
				return err
			}
		}
		if _, err := tx.DeleteExpiredSessions(ctx, s.now().UnixMilli()); err != nil {
			return err
		}
		return tx.CreateSession(ctx, storedb.CreateSessionParams{
			TokenHash: session.Digest[:], UserID: verified.UserID, ExpiresAtMS: session.Expires.UnixMilli(),
		})
	})
	if err != nil {
		return 0, err
	}
	s.throttle.succeed(username)
	return verified.UserID, nil
}

// verify checks the password against the stored hash without holding the
// writer and returns the credentials it matched.
func (s *Service) verify(ctx context.Context, username, password string) (storedb.LocalCredential, error) {
	if wait := s.throttle.wait(username, s.now()); wait > 0 {
		return storedb.LocalCredential{}, &ThrottledError{RetryAfter: wait}
	}
	release, err := s.acquireHashing(ctx)
	if err != nil {
		return storedb.LocalCredential{}, err
	}
	defer release()
	// Check again: other attempts may have failed while this one waited.
	if wait := s.throttle.wait(username, s.now()); wait > 0 {
		return storedb.LocalCredential{}, &ThrottledError{RetryAfter: wait}
	}
	credentials, err := s.db.Read().GetLocalCredentialsByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		// Spend the same time as a real check so timing does not reveal usernames.
		_, _ = VerifyPassword(s.dummyHash(), password)
		s.throttle.fail(username, s.now())
		return storedb.LocalCredential{}, ErrInvalidCredentials
	}
	if err != nil {
		return storedb.LocalCredential{}, err
	}
	ok, err := VerifyPassword(credentials.PasswordHash, password)
	if err != nil {
		return storedb.LocalCredential{}, err
	}
	if !ok {
		s.throttle.fail(username, s.now())
		return storedb.LocalCredential{}, ErrInvalidCredentials
	}
	return credentials, nil
}

// SetOwn sets or changes the signed-in account's username and password. An
// empty password keeps the current one, and an empty username keeps the
// current username. Outstanding reset links are revoked. It returns the
// saved username.
//
// session is the digest of the browser session that made the request. The
// write transaction checks that it still belongs to the account, so a request
// that started before a reset revoked the session cannot undo the reset; it
// returns ErrAccountNotFound instead.
func (s *Service) SetOwn(ctx context.Context, userID int64, session [32]byte, username, password string) (string, error) {
	return s.update(ctx, credentialUpdate{
		username: username, password: password,
		account: func(tx *storage.Tx) (int64, error) {
			user, err := tx.GetSessionUser(ctx, storedb.GetSessionUserParams{TokenHash: session[:], NowMS: s.now().UnixMilli()})
			if errors.Is(err, sql.ErrNoRows) || (err == nil && user.ID != userID) {
				return 0, ErrAccountNotFound
			}
			return user.ID, err
		},
	})
}

// OperatorReset sets a new password for an account from the command line,
// revoking its sessions and reset links. It keeps the account's role and
// Spotify credentials. username is required when the account has none yet.
func (s *Service) OperatorReset(ctx context.Context, userID int64, username, password string) (string, error) {
	if password == "" {
		return "", ErrInvalidPassword
	}
	return s.update(ctx, credentialUpdate{
		username: username, password: password, revokeSessions: true,
		account: func(*storage.Tx) (int64, error) { return userID, nil },
	})
}

// CreateResetLink lets an admin create a single-use reset token for an
// account. It replaces the account's earlier reset links. Only a digest of
// the token is stored.
func (s *Service) CreateResetLink(ctx context.Context, session [32]byte, targetID int64) (string, time.Time, error) {
	var token [resetTokenBytes]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", time.Time{}, err
	}
	digest := sha256.Sum256(token[:])
	now := s.now()
	expires := now.Add(ResetLinkLifetime)
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		actor, err := tx.GetSessionUser(ctx, storedb.GetSessionUserParams{
			TokenHash: session[:], NowMS: s.now().UnixMilli(),
		})
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !actor.Admin) {
			return ErrAdminRequired
		}
		if err != nil {
			return err
		}
		if _, err := tx.GetUser(ctx, targetID); errors.Is(err, sql.ErrNoRows) {
			return ErrAccountNotFound
		} else if err != nil {
			return err
		}
		if _, err := tx.DeleteExpiredPasswordResetTokens(ctx, now.UnixMilli()); err != nil {
			return err
		}
		if _, err := tx.DeleteUserPasswordResetTokens(ctx, targetID); err != nil {
			return err
		}
		return tx.CreatePasswordResetToken(ctx, storedb.CreatePasswordResetTokenParams{
			TokenHash: digest[:], UserID: targetID, ExpiresAtMS: expires.UnixMilli(),
		})
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return base64.RawURLEncoding.EncodeToString(token[:]), expires, nil
}

// InspectReset describes the account an unexpired reset token belongs to.
func (s *Service) InspectReset(ctx context.Context, token string) (ResetAccount, error) {
	digest, ok := resetDigest(token)
	if !ok {
		return ResetAccount{}, ErrResetLinkInvalid
	}
	q := s.db.Read()
	reset, err := q.GetPasswordResetToken(ctx, storedb.GetPasswordResetTokenParams{TokenHash: digest[:], NowMS: s.now().UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		return ResetAccount{}, ErrResetLinkInvalid
	}
	if err != nil {
		return ResetAccount{}, err
	}
	user, err := q.GetUser(ctx, reset.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return ResetAccount{}, ErrResetLinkInvalid
	}
	if err != nil {
		return ResetAccount{}, err
	}
	account := ResetAccount{DisplayName: user.DisplayName}
	credentials, err := q.GetLocalCredentials(ctx, user.ID)
	switch {
	case err == nil:
		account.Username = credentials.Username
	case errors.Is(err, sql.ErrNoRows):
		account.Suggested, err = suggest(ctx, q, user)
		if err != nil {
			return ResetAccount{}, err
		}
	default:
		return ResetAccount{}, err
	}
	return account, nil
}

// Reset consumes a reset token and sets a new password in one transaction. It
// revokes the account's sessions and reset links. username is required when
// the account has no local username yet and ignored otherwise. It returns the
// username to sign in with.
func (s *Service) Reset(ctx context.Context, token, username, password string) (string, error) {
	digest, ok := resetDigest(token)
	if !ok {
		return "", ErrResetLinkInvalid
	}
	if password == "" {
		return "", ErrInvalidPassword
	}
	// Reject unknown and expired links before spending a password hash on
	// them. The write transaction checks again, which keeps links single use.
	if _, err := s.db.Read().GetPasswordResetToken(ctx, storedb.GetPasswordResetTokenParams{
		TokenHash: digest[:], NowMS: s.now().UnixMilli(),
	}); errors.Is(err, sql.ErrNoRows) {
		return "", ErrResetLinkInvalid
	} else if err != nil {
		return "", err
	}
	return s.update(ctx, credentialUpdate{
		username: username, password: password, revokeSessions: true, keepUsername: true,
		account: func(tx *storage.Tx) (int64, error) {
			reset, err := tx.GetPasswordResetToken(ctx, storedb.GetPasswordResetTokenParams{
				TokenHash: digest[:], NowMS: s.now().UnixMilli(),
			})
			if errors.Is(err, sql.ErrNoRows) {
				return 0, ErrResetLinkInvalid
			}
			return reset.UserID, err
		},
	})
}

type credentialUpdate struct {
	username, password string
	// account resolves the account inside the write transaction.
	account        func(*storage.Tx) (int64, error)
	revokeSessions bool
	// keepUsername ignores username when the account already has one.
	keepUsername bool
}

// update is the single path that changes local credentials. Hashing runs
// before the write transaction; the transaction checks the account, applies
// the username and hash, and revokes reset links and, if asked, sessions.
func (s *Service) update(ctx context.Context, change credentialUpdate) (string, error) {
	var username string
	if change.username != "" {
		var err error
		if username, err = NormalizeUsername(change.username); err != nil {
			return "", err
		}
	}
	var hash string
	if change.password != "" {
		if err := ValidatePassword(change.password); err != nil {
			return "", err
		}
		release, err := s.acquireHashing(ctx)
		if err != nil {
			return "", err
		}
		hash, err = hashWith(change.password, s.params)
		release()
		if err != nil {
			return "", err
		}
	}
	var saved string
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		userID, err := change.account(tx)
		if err != nil {
			return err
		}
		if _, err := tx.GetUser(ctx, userID); errors.Is(err, sql.ErrNoRows) {
			return ErrAccountNotFound
		} else if err != nil {
			return err
		}
		current, err := tx.GetLocalCredentials(ctx, userID)
		exists := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		name, passwordHash := username, hash
		if name == "" || (exists && change.keepUsername) {
			if !exists {
				return ErrUsernameRequired
			}
			name = current.Username
		}
		if passwordHash == "" {
			if !exists {
				return ErrPasswordRequired
			}
			passwordHash = current.PasswordHash
		}
		owner, err := tx.GetLocalCredentialsByUsername(ctx, name)
		if err == nil && owner.UserID != userID {
			return ErrUsernameTaken
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := tx.PutLocalCredentials(ctx, storedb.PutLocalCredentialsParams{
			UserID: userID, Username: name, PasswordHash: passwordHash, UpdatedAtMS: s.now().UnixMilli(),
		}); err != nil {
			if uniqueViolation(err) {
				return ErrUsernameTaken
			}
			return err
		}
		if _, err := tx.DeleteUserPasswordResetTokens(ctx, userID); err != nil {
			return err
		}
		if change.revokeSessions {
			if _, err := tx.DeleteUserSessions(ctx, userID); err != nil {
				return err
			}
		}
		saved = name
		return nil
	})
	if err != nil {
		return "", err
	}
	if hash != "" {
		s.throttle.succeed(saved)
	}
	return saved, nil
}

func (s *Service) acquireHashing(ctx context.Context) (func(), error) {
	select {
	case s.hashing <- struct{}{}:
		return func() { <-s.hashing }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) dummyHash() string {
	s.dummyOnce.Do(func() {
		s.dummy, _ = hashWith(rand.Text(), s.params)
	})
	return s.dummy
}

func resetDigest(token string) ([32]byte, bool) {
	if len(token) != base64.RawURLEncoding.EncodedLen(resetTokenBytes) {
		return [32]byte{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != resetTokenBytes {
		return [32]byte{}, false
	}
	return sha256.Sum256(raw), true
}

func uniqueViolation(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
