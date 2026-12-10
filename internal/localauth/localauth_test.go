package localauth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

// Cheap parameters keep the tests fast. The encoded hash records them.
var testParams = hashParams{memoryKiB: 64, time: 1, threads: 1}

func TestNormalizeUsername(t *testing.T) {
	for input, want := range map[string]string{
		"  Alice ": "alice", "DJ.Night_owl-7": "dj.night_owl-7", "abc": "abc", strings.Repeat("a", 32): strings.Repeat("a", 32),
	} {
		got, err := NormalizeUsername(input)
		if err != nil || got != want {
			t.Errorf("NormalizeUsername(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "ab", "with space", "émile", ".dot", "dash-", strings.Repeat("a", 33), "semi;colon"} {
		if _, err := NormalizeUsername(input); !errors.Is(err, ErrInvalidUsername) {
			t.Errorf("NormalizeUsername(%q) accepted an invalid username", input)
		}
	}
}

func TestSuggestion(t *testing.T) {
	for source, want := range map[string]string{
		"SpotifyUser":            "spotifyuser",
		"Jane Doe":               "janedoe",
		"__x.y__":                "x.y",
		"31abcdEFGH":             "31abcdefgh",
		"Ünïcode Ö":              "ncode",
		"ab":                     "",
		"日本語":                    "",
		strings.Repeat("ab", 20): strings.Repeat("ab", 16),
	} {
		if got := suggestion(source); got != want {
			t.Errorf("suggestion(%q) = %q, want %q", source, got, want)
		}
	}
}

func TestPasswordHash(t *testing.T) {
	if err := ValidatePassword("short"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatal("accepted a short password")
	}
	if err := ValidatePassword(strings.Repeat("x", MaxPasswordBytes+1)); !errors.Is(err, ErrInvalidPassword) {
		t.Fatal("accepted a long password")
	}
	first, err := HashPassword("correct horse")
	must(t, err)
	second, err := HashPassword("correct horse")
	must(t, err)
	if first == second || !strings.HasPrefix(first, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hashes are not salted Argon2id PHC strings: %q %q", first, second)
	}
	for password, want := range map[string]bool{"correct horse": true, "correct horsE": false, "": false} {
		ok, err := VerifyPassword(first, password)
		if err != nil || ok != want {
			t.Errorf("VerifyPassword(%q) = %v, %v", password, ok, err)
		}
	}
	for _, malformed := range []string{"", "$argon2i$v=19$m=64,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA", "$argon2id$v=19$m=99999999,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA"} {
		if _, err := VerifyPassword(malformed, "x"); err == nil {
			t.Errorf("VerifyPassword accepted %q", malformed)
		}
	}
}

func TestThrottleDelaysRepeatedFailures(t *testing.T) {
	limiter := newThrottle()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for range freeFailures - 1 {
		limiter.fail("alice", now)
	}
	if wait := limiter.wait("alice", now); wait != 0 {
		t.Fatalf("delayed before %d failures: %s", freeFailures, wait)
	}
	limiter.fail("alice", now)
	if wait := limiter.wait("alice", now); wait != firstDelay {
		t.Fatalf("first delay = %s", wait)
	}
	for range 10 {
		limiter.fail("alice", now)
	}
	if wait := limiter.wait("alice", now); wait != maxDelay {
		t.Fatalf("delay capped at %s, want %s", wait, maxDelay)
	}
	if wait := limiter.wait("bob", now); wait != 0 {
		t.Fatal("another username was delayed")
	}
	if wait := limiter.wait("alice", now.Add(maxDelay)); wait != 0 {
		t.Fatal("delay did not expire")
	}
	limiter.succeed("alice")
	if limiter.wait("alice", now) != 0 {
		t.Fatal("success did not clear failures")
	}
}

type fixture struct {
	db      *storage.Store
	auth    *Service
	admin   int64
	user    int64
	clock   time.Time
	session [32]byte
	// adminSession is a browser session of the admin account.
	adminSession [32]byte
}

func setup(t *testing.T) *fixture {
	t.Helper()
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "auth.sqlite"))
	must(t, err)
	t.Cleanup(func() { must(t, db.Close()) })
	f := &fixture{db: db, auth: New(db), clock: time.Now()}
	f.auth.params = testParams
	f.auth.now = func() time.Time { return f.clock }
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		admin, err := tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "Admin.Spotify", DisplayName: "Admin", Admin: true})
		if err != nil {
			return err
		}
		user, err := tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "日本", DisplayName: "Jane Doe"})
		if err != nil {
			return err
		}
		f.admin, f.user = admin.ID, user.ID
		return nil
	}))
	f.session = f.newSession(t, f.user, "session")
	f.adminSession = f.newSession(t, f.admin, "admin session")
	return f
}

func (f *fixture) newSession(t *testing.T, userID int64, name string) [32]byte {
	t.Helper()
	digest := sha256.Sum256([]byte(name))
	must(t, f.db.Write(t.Context(), func(tx *storage.Tx) error {
		return tx.CreateSession(t.Context(), storedb.CreateSessionParams{TokenHash: digest[:], UserID: userID, ExpiresAtMS: f.clock.Add(time.Hour).UnixMilli()})
	}))
	return digest
}

func (f *fixture) sessionUser(t *testing.T, digest [32]byte) int64 {
	t.Helper()
	user, err := f.db.Read().GetSessionUser(t.Context(), storedb.GetSessionUserParams{TokenHash: digest[:], NowMS: f.clock.UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		return 0
	}
	must(t, err)
	return user.ID
}

func TestEnrollmentAndSignIn(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	status, err := f.auth.Status(ctx, f.admin)
	must(t, err)
	if status != (Status{Suggested: "admin.spotify"}) {
		t.Fatalf("admin status %+v", status)
	}
	// The Spotify username has no usable characters, so the display name is used.
	status, err = f.auth.Status(ctx, f.user)
	must(t, err)
	if status.Suggested != "janedoe" {
		t.Fatalf("user suggestion %q", status.Suggested)
	}
	if _, err := f.auth.SetOwn(ctx, f.user, f.session, "janedoe", ""); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("enrollment without a password: %v", err)
	}
	if _, err := f.auth.SetOwn(ctx, f.user, f.session, "", "long enough"); !errors.Is(err, ErrUsernameRequired) {
		t.Fatalf("enrollment without a username: %v", err)
	}
	saved, err := f.auth.SetOwn(ctx, f.user, f.session, "  JaneDoe ", "first password")
	must(t, err)
	if saved != "janedoe" {
		t.Fatalf("saved username %q", saved)
	}
	// The admin's suggestion stays free, and a taken name is refused in any case.
	if _, err := f.auth.SetOwn(ctx, f.admin, f.adminSession, "JANEDOE", "admin password"); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate username: %v", err)
	}
	if _, err := f.auth.SetOwn(ctx, f.admin, f.adminSession, "admin.spotify", "admin password"); err != nil {
		t.Fatal(err)
	}
	id, err := f.auth.Authenticate(ctx, "JaneDoe", "first password")
	if err != nil || id != f.user {
		t.Fatalf("sign-in returned %d, %v", id, err)
	}
	id, err = f.auth.Authenticate(ctx, "admin.spotify", "admin password")
	if err != nil || id != f.admin {
		t.Fatalf("admin sign-in returned %d, %v", id, err)
	}
	for _, attempt := range [][2]string{{"janedoe", "wrong password"}, {"nobody", "first password"}, {"bad name!", "x"}} {
		if _, err := f.auth.Authenticate(ctx, attempt[0], attempt[1]); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("Authenticate(%q) = %v", attempt[0], err)
		}
	}
	// Change only the username, then only the password.
	if saved, err = f.auth.SetOwn(ctx, f.user, f.session, "jane", ""); err != nil || saved != "jane" {
		t.Fatalf("rename returned %q, %v", saved, err)
	}
	_, err = f.auth.SetOwn(ctx, f.user, f.session, "", "second password")
	must(t, err)
	if _, err := f.auth.Authenticate(ctx, "jane", "first password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("old password still works")
	}
	if id, err := f.auth.Authenticate(ctx, "jane", "second password"); err != nil || id != f.user {
		t.Fatalf("new password returned %d, %v", id, err)
	}
	// A self-service change keeps the browser session.
	if _, err := f.db.Read().GetSessionUser(ctx, storedb.GetSessionUserParams{TokenHash: f.session[:], NowMS: f.clock.UnixMilli()}); err != nil {
		t.Fatalf("own change revoked the session: %v", err)
	}
	// Deleting the account removes its credentials.
	must(t, f.db.Write(ctx, func(tx *storage.Tx) error { return tx.DeleteAccount(ctx, f.user) }))
	if _, err := f.auth.Authenticate(ctx, "jane", "second password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("deleted account signed in: %v", err)
	}
}

func TestAuthenticateThrottlesFailures(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	_, err := f.auth.SetOwn(ctx, f.user, f.session, "janedoe", "right password")
	must(t, err)
	for range freeFailures {
		if _, err := f.auth.Authenticate(ctx, "janedoe", "wrong password"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	var throttled *ThrottledError
	if _, err := f.auth.Authenticate(ctx, "JaneDoe", "right password"); !errors.As(err, &throttled) || throttled.RetryAfter != firstDelay {
		t.Fatalf("throttled sign-in returned %v", err)
	}
	f.clock = f.clock.Add(firstDelay)
	if id, err := f.auth.Authenticate(ctx, "janedoe", "right password"); err != nil || id != f.user {
		t.Fatalf("sign-in after the delay returned %d, %v", id, err)
	}
	if _, err := f.auth.Authenticate(ctx, "janedoe", "wrong password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("success did not reset the failures")
	}
}

func TestTakenSpotifyUsernameLeavesSuggestionEmpty(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	_, err := f.auth.SetOwn(ctx, f.user, f.session, "admin.spotify", "member password")
	must(t, err)
	status, err := f.auth.Status(ctx, f.admin)
	must(t, err)
	if status.Suggested != "" {
		t.Fatalf("taken suggestion returned %q", status.Suggested)
	}
}

func TestResetLinkIsAdminOnlySingleUseAndRevokesSessions(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	if _, _, err := f.auth.CreateResetLink(ctx, f.session, f.admin); !errors.Is(err, ErrAdminRequired) {
		t.Fatalf("member created a reset link: %v", err)
	}
	if _, _, err := f.auth.CreateResetLink(ctx, f.adminSession, 999); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("reset link for a missing account: %v", err)
	}
	older, _, err := f.auth.CreateResetLink(ctx, f.adminSession, f.user)
	must(t, err)
	token, expires, err := f.auth.CreateResetLink(ctx, f.adminSession, f.user)
	must(t, err)
	if !expires.Equal(f.clock.Add(ResetLinkLifetime)) || len(token) != 43 {
		t.Fatalf("token %q expires %s", token, expires)
	}
	digest, _ := resetDigest(token)
	stored, err := f.db.Read().GetPasswordResetToken(ctx, storedb.GetPasswordResetTokenParams{TokenHash: digest[:], NowMS: f.clock.UnixMilli()})
	must(t, err)
	if string(stored.TokenHash) == token {
		t.Fatal("stored the raw token")
	}
	if _, err := f.auth.InspectReset(ctx, older); !errors.Is(err, ErrResetLinkInvalid) {
		t.Fatal("a newer link did not replace the older one")
	}
	account, err := f.auth.InspectReset(ctx, token)
	must(t, err)
	if account != (ResetAccount{DisplayName: "Jane Doe", Suggested: "janedoe"}) {
		t.Fatalf("reset account %+v", account)
	}
	if _, err := f.auth.Reset(ctx, token, "", "new password"); !errors.Is(err, ErrUsernameRequired) {
		t.Fatalf("first-time reset without a username: %v", err)
	}
	if _, err := f.auth.Reset(ctx, token, "janedoe", "short"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("short password: %v", err)
	}
	// Failed attempts leave the link usable.
	username, err := f.auth.Reset(ctx, token, "JaneDoe", "new password")
	if err != nil || username != "janedoe" {
		t.Fatalf("reset returned %q, %v", username, err)
	}
	if _, err := f.auth.Reset(ctx, token, "janedoe", "another password"); !errors.Is(err, ErrResetLinkInvalid) {
		t.Fatalf("reused link: %v", err)
	}
	if _, err := f.db.Read().GetSessionUser(ctx, storedb.GetSessionUserParams{TokenHash: f.session[:], NowMS: f.clock.UnixMilli()}); err == nil {
		t.Fatal("reset kept the account's session")
	}
	if id, err := f.auth.Authenticate(ctx, "janedoe", "new password"); err != nil || id != f.user {
		t.Fatalf("sign-in after reset returned %d, %v", id, err)
	}
	user, err := f.db.Read().GetUser(ctx, f.user)
	must(t, err)
	if user.Admin || user.SpotifyID != "日本" {
		t.Fatalf("reset changed the account: %+v", user)
	}

	// A second reset keeps the existing username and ignores a new one.
	token, _, err = f.auth.CreateResetLink(ctx, f.adminSession, f.user)
	must(t, err)
	account, err = f.auth.InspectReset(ctx, token)
	must(t, err)
	if account != (ResetAccount{DisplayName: "Jane Doe", Username: "janedoe"}) {
		t.Fatalf("reset account %+v", account)
	}
	f.clock = f.clock.Add(ResetLinkLifetime)
	if _, err := f.auth.Reset(ctx, token, "", "expired password"); !errors.Is(err, ErrResetLinkInvalid) {
		t.Fatalf("expired link: %v", err)
	}
	f.clock = f.clock.Add(-ResetLinkLifetime)
	// Changing the password yourself also revokes outstanding links. The reset
	// revoked f.session, so sign in again first.
	_, err = f.auth.SetOwn(ctx, f.user, f.newSession(t, f.user, "after reset"), "", "self service")
	must(t, err)
	if _, err := f.auth.InspectReset(ctx, token); !errors.Is(err, ErrResetLinkInvalid) {
		t.Fatal("own password change kept the reset link")
	}
	for _, malformed := range []string{"", "x", strings.Repeat("!", 43)} {
		if _, err := f.auth.InspectReset(ctx, malformed); !errors.Is(err, ErrResetLinkInvalid) {
			t.Fatalf("malformed token %q: %v", malformed, err)
		}
	}
}

func TestConcurrentResetsConsumeTheLinkOnce(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	token, _, err := f.auth.CreateResetLink(ctx, f.adminSession, f.user)
	must(t, err)
	var wg sync.WaitGroup
	results := make(chan error, 4)
	for i := range 4 {
		wg.Go(func() {
			_, err := f.auth.Reset(ctx, token, "janedoe", "password "+string(rune('a'+i)))
			results <- err
		})
	}
	wg.Wait()
	close(results)
	succeeded := 0
	for err := range results {
		switch {
		case err == nil:
			succeeded++
		case !errors.Is(err, ErrResetLinkInvalid):
			t.Fatal(err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("%d resets succeeded with one link", succeeded)
	}
}

func TestOperatorResetForAccountWithoutLocalLogin(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	token, _, err := f.auth.CreateResetLink(ctx, f.adminSession, f.admin)
	must(t, err)
	if _, err := f.auth.OperatorReset(ctx, f.admin, "", "operator password"); !errors.Is(err, ErrUsernameRequired) {
		t.Fatalf("first-time operator reset without username: %v", err)
	}
	username, err := f.auth.OperatorReset(ctx, f.admin, "Owner", "operator password")
	if err != nil || username != "owner" {
		t.Fatalf("operator reset returned %q, %v", username, err)
	}
	if _, err := f.auth.InspectReset(ctx, token); !errors.Is(err, ErrResetLinkInvalid) {
		t.Fatal("operator reset kept the reset link")
	}
	if _, _, err := f.auth.CreateResetLink(ctx, f.adminSession, f.user); !errors.Is(err, ErrAdminRequired) {
		t.Fatalf("revoked admin session created a reset link: %v", err)
	}
	if id, err := f.auth.Authenticate(ctx, "owner", "operator password"); err != nil || id != f.admin {
		t.Fatalf("sign-in returned %d, %v", id, err)
	}
	admin, err := f.db.Read().GetUser(ctx, f.admin)
	must(t, err)
	if !admin.Admin {
		t.Fatal("operator reset removed the admin role")
	}
	accounts, err := f.auth.Accounts(ctx)
	must(t, err)
	if len(accounts) != 2 || accounts[0].Username != "owner" || accounts[1].Username != "" || !accounts[0].Admin {
		t.Fatalf("accounts %+v", accounts)
	}
}

func TestAuthenticateWaitsForCanceledContext(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithCancel(t.Context())
	for range concurrentHashes {
		f.auth.hashing <- struct{}{}
	}
	cancel()
	if _, err := f.auth.Authenticate(ctx, "janedoe", "any password"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Authenticate returned %v", err)
	}
}

func TestSignInStoresSessionWithCredentialCheck(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	_, err := f.auth.SetOwn(ctx, f.user, f.session, "janedoe", "right password")
	must(t, err)
	fresh := BrowserSession{Digest: sha256.Sum256([]byte("fresh")), Expires: f.clock.Add(time.Hour), Replaces: &f.session}
	id, err := f.auth.SignIn(ctx, "JaneDoe", "right password", &fresh)
	if err != nil || id != f.user {
		t.Fatalf("SignIn returned %d, %v", id, err)
	}
	if f.sessionUser(t, fresh.Digest) != f.user || f.sessionUser(t, f.session) != 0 {
		t.Fatal("sign-in did not replace the previous session")
	}
	wrong := BrowserSession{Digest: sha256.Sum256([]byte("wrong")), Expires: f.clock.Add(time.Hour), Replaces: &fresh.Digest}
	if _, err := f.auth.SignIn(ctx, "janedoe", "wrong password", &wrong); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if f.sessionUser(t, wrong.Digest) != 0 || f.sessionUser(t, fresh.Digest) != f.user {
		t.Fatal("a failed sign-in changed sessions")
	}
}

// A reset that commits after the password check but before the session is
// stored must win: the sign-in fails and leaves no session behind.
func TestSignInRacingResetLeavesNoSession(t *testing.T) {
	for name, change := range map[string]func(*fixture) error{
		"operator reset": func(f *fixture) error {
			_, err := f.auth.OperatorReset(t.Context(), f.user, "", "operator password")
			return err
		},
		"reset link": func(f *fixture) error {
			token, _, err := f.auth.CreateResetLink(t.Context(), f.adminSession, f.user)
			if err != nil {
				return err
			}
			_, err = f.auth.Reset(t.Context(), token, "", "link password")
			return err
		},
		"rename": func(f *fixture) error {
			_, err := f.auth.SetOwn(t.Context(), f.user, f.newSession(t, f.user, "rename"), "renamed", "")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			ctx := t.Context()
			_, err := f.auth.SetOwn(ctx, f.user, f.session, "janedoe", "old password")
			must(t, err)
			f.auth.afterVerify = func() { must(t, change(f)) }
			stale := BrowserSession{Digest: sha256.Sum256([]byte("stale")), Expires: f.clock.Add(time.Hour)}
			if _, err := f.auth.SignIn(ctx, "janedoe", "old password", &stale); !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("superseded sign-in returned %v", err)
			}
			if f.sessionUser(t, stale.Digest) != 0 {
				t.Fatal("a session based on the superseded password survived")
			}
		})
	}
}

// A credential change whose session was revoked by a reset while its password
// was being hashed must not undo the reset.
func TestSetOwnWithRevokedSessionCannotUndoReset(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	_, err := f.auth.SetOwn(ctx, f.user, f.session, "janedoe", "old password")
	must(t, err)
	if _, err := f.auth.SetOwn(ctx, f.user, f.adminSession, "", "other account"); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("another account's session changed the password: %v", err)
	}
	_, err = f.auth.OperatorReset(ctx, f.user, "", "operator password")
	must(t, err)
	if _, err := f.auth.SetOwn(ctx, f.user, f.session, "", "stale password"); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("revoked session changed the password: %v", err)
	}
	if id, err := f.auth.Authenticate(ctx, "janedoe", "operator password"); err != nil || id != f.user {
		t.Fatalf("reset password returned %d, %v", id, err)
	}
}

func TestResetChecksTokenBeforeHashing(t *testing.T) {
	f := setup(t)
	// With every hashing slot held, a hash attempt waits until the deadline,
	// so ErrResetLinkInvalid shows the token was checked first.
	for range concurrentHashes {
		f.auth.hashing <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	unknown := strings.Repeat("A", 43)
	if _, err := f.auth.Reset(ctx, unknown, "janedoe", "long enough"); !errors.Is(err, ErrResetLinkInvalid) {
		t.Fatalf("unknown link returned %v", err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
