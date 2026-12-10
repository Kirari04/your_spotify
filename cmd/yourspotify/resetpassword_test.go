package main

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/localauth"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type scriptedPrompt struct {
	t       *testing.T
	lines   []string
	secrets []string
	shown   strings.Builder
}

func (p *scriptedPrompt) Line(prompt string) (string, error) {
	p.shown.WriteString(prompt)
	if len(p.lines) == 0 {
		p.t.Fatalf("unexpected prompt %q", prompt)
	}
	line := p.lines[0]
	p.lines = p.lines[1:]
	return line, nil
}

func (p *scriptedPrompt) Secret(prompt string) (string, error) {
	p.shown.WriteString(prompt)
	if len(p.secrets) == 0 {
		p.t.Fatalf("unexpected secret prompt %q", prompt)
	}
	secret := p.secrets[0]
	p.secrets = p.secrets[1:]
	return secret, nil
}

type cliFixture struct {
	db                   *storage.Store
	auth                 *localauth.Service
	admin, first, second int64
	session              [32]byte
}

func setupCLI(t *testing.T) cliFixture {
	t.Helper()
	ctx := t.Context()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "cli.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := cliFixture{db: db, auth: localauth.New(db), session: sha256.Sum256([]byte("admin session"))}
	err = db.Write(ctx, func(tx *storage.Tx) error {
		ids := []*int64{&f.admin, &f.first, &f.second}
		for i, user := range []storedb.CreateUserParams{
			{SpotifyID: "Owner.Account", DisplayName: "Owner", Admin: true},
			{SpotifyID: "listener-one", DisplayName: "Listener"},
			{SpotifyID: "listener-two", DisplayName: "Listener"},
		} {
			created, err := tx.CreateUser(ctx, user)
			if err != nil {
				return err
			}
			*ids[i] = created.ID
		}
		if _, err := tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
			UserID: f.admin, TokenType: "Bearer", AccessToken: sql.NullString{String: "access", Valid: true},
			RefreshToken: sql.NullString{String: "refresh", Valid: true},
		}); err != nil {
			return err
		}
		return tx.CreateSession(ctx, storedb.CreateSessionParams{
			TokenHash: f.session[:], UserID: f.admin, ExpiresAtMS: time.Now().Add(time.Hour).UnixMilli(),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// The sole admin never set up local sign-in and cannot reach Spotify. The
// operator finds the account, accepts the suggested username, and sets a password.
func TestResetPasswordRecoversSoleAdmin(t *testing.T) {
	f := setupCLI(t)
	ctx := t.Context()
	prompt := &scriptedPrompt{t: t,
		lines:   []string{"nobody", "OWN", "1", "y", ""},
		secrets: []string{"short", "new owner password", "mismatch!!", "new owner password", "new owner password"},
	}
	var out strings.Builder
	if err := resetPassword(ctx, f.auth, prompt, &out, ""); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	output := out.String()
	for _, want := range []string{
		"No accounts match.", "1) Owner · no local sign-in · admin\n", "do not match", `username "owner.account"`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("output lacks %q:\n%s", want, output)
		}
	}
	if !strings.Contains(prompt.shown.String(), "Username [owner.account]: ") {
		t.Fatalf("no username suggestion:\n%s", prompt.shown.String())
	}
	if strings.Contains(output, "new owner password") {
		t.Fatal("echoed the password")
	}
	if id, err := f.auth.Authenticate(ctx, "owner.account", "new owner password"); err != nil || id != f.admin {
		t.Fatalf("sign-in returned %d, %v", id, err)
	}
	user, err := f.db.Read().GetUser(ctx, f.admin)
	if err != nil || !user.Admin {
		t.Fatalf("admin role lost: %+v, %v", user, err)
	}
	credentials, err := f.db.Read().GetSpotifyCredentials(ctx, f.admin)
	if err != nil || credentials.AccessToken.String != "access" || credentials.RefreshToken.String != "refresh" {
		t.Fatalf("Spotify credentials changed: %+v, %v", credentials, err)
	}
	if _, err := f.db.Read().GetSessionUser(ctx, storedb.GetSessionUserParams{TokenHash: f.session[:], NowMS: time.Now().UnixMilli()}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("session was not revoked: %v", err)
	}
}

func TestResetPasswordDisambiguatesAndSelectsByUsername(t *testing.T) {
	f := setupCLI(t)
	ctx := t.Context()
	if _, err := f.auth.OperatorReset(ctx, f.second, "second", "old password"); err != nil {
		t.Fatal(err)
	}
	// Duplicate display names show the Spotify username. Choosing the first
	// suggests its Spotify username, and a taken name is refused.
	prompt := &scriptedPrompt{t: t,
		lines:   []string{"listener", "", "listener", "1", "yes", "Second", "first.listener"},
		secrets: []string{"first password", "first password"},
	}
	var out strings.Builder
	if err := resetPassword(ctx, f.auth, prompt, &out, ""); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, want := range []string{
		"1) Listener · no local sign-in · member · Spotify listener-one\n",
		"2) Listener · username second · member · Spotify listener-two\n",
		"another account already uses this username",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output lacks %q:\n%s", want, out.String())
		}
	}
	if !strings.Contains(prompt.shown.String(), "Username [listener-one]: ") {
		t.Fatalf("prompts:\n%s", prompt.shown.String())
	}
	if id, err := f.auth.Authenticate(ctx, "first.listener", "first password"); err != nil || id != f.first {
		t.Fatalf("sign-in returned %d, %v", id, err)
	}

	// --username selects the account directly and keeps its username.
	prompt = &scriptedPrompt{t: t, lines: []string{"y"}, secrets: []string{"second password", "second password"}}
	out.Reset()
	if err := resetPassword(ctx, f.auth, prompt, &out, "SECOND"); err != nil {
		t.Fatal(err)
	}
	if id, err := f.auth.Authenticate(ctx, "second", "second password"); err != nil || id != f.second {
		t.Fatalf("sign-in returned %d, %v", id, err)
	}
	if err := resetPassword(ctx, f.auth, &scriptedPrompt{t: t}, &out, "missing"); err == nil {
		t.Fatal("selected a missing username")
	}
	// Declining the confirmation changes nothing.
	prompt = &scriptedPrompt{t: t, lines: []string{"n"}}
	if err := resetPassword(ctx, f.auth, prompt, &out, "second"); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("declined reset returned %v", err)
	}
	if _, err := f.auth.Authenticate(ctx, "second", "second password"); err != nil {
		t.Fatal(err)
	}
}

func TestDescribeStripsTerminalControls(t *testing.T) {
	account := localauth.Account{DisplayName: "Eve\x1b[2J‮evil\r", SpotifyID: "id\x07​", Username: "eve"}
	if got, want := describe(account, true), "Eve[2Jevil · username eve · member · Spotify id"; got != want {
		t.Fatalf("describe = %q, want %q", got, want)
	}
}
