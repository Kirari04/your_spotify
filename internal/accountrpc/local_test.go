package accountrpc_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/localauth"
)

func TestOwnLocalLogin(t *testing.T) {
	f := setup(t)
	for _, method := range []string{"GetLocalLogin", "SetLocalLogin"} {
		rpc(t, f, "", method, "{}", 401, nil)
		rpc(t, f, shareToken, method, "{}", 401, nil)
	}
	status := new(v1.GetLocalLoginResponse)
	rpc(t, f, userCookie, "GetLocalLogin", "{}", 200, status)
	if status.GetUsername() != "" || status.GetSuggestedUsername() != "spotify-listener" {
		t.Fatalf("initial local login %v", status)
	}
	rpc(t, f, userCookie, "SetLocalLogin", `{"username":"listener"}`, 400, nil)
	rpc(t, f, userCookie, "SetLocalLogin", `{"username":"a b","password":"long enough"}`, 400, nil)
	rpc(t, f, userCookie, "SetLocalLogin", `{"username":"listener","password":"short"}`, 400, nil)
	saved := new(v1.SetLocalLoginResponse)
	rpc(t, f, userCookie, "SetLocalLogin", `{"username":"Listener","password":"long enough"}`, 200, saved)
	if saved.GetUsername() != "listener" {
		t.Fatalf("saved %q", saved.GetUsername())
	}
	w := request(t.Context(), f, adminCookie, "SetLocalLogin", `{"username":"LISTENER","password":"another one"}`)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "already_exists") {
		t.Fatalf("duplicate username returned %d: %s", w.Code, w.Body)
	}
	rpc(t, f, userCookie, "GetLocalLogin", "{}", 200, status)
	if status.GetUsername() != "listener" || status.GetSuggestedUsername() != "" {
		t.Fatalf("local login after setup %v", status)
	}
	// The stored hash is Argon2id, never the password.
	stored, err := f.db.Read().GetLocalCredentials(t.Context(), f.user)
	must(t, err)
	if !strings.HasPrefix(stored.PasswordHash, "$argon2id$") || strings.Contains(stored.PasswordHash, "long enough") {
		t.Fatal("password was not hashed")
	}
	users := new(v1.ListUsersResponse)
	rpc(t, f, adminCookie, "ListUsers", "{}", 200, users)
	if users.GetUsers()[1].GetLocalUsername() != "listener" || users.GetUsers()[0].GetLocalUsername() != "" {
		t.Fatalf("listed users %v", users)
	}
}

func TestPasswordResetLinkIsAdminOnly(t *testing.T) {
	f := setup(t)
	body := fmt.Sprintf(`{"id":"%d"}`, f.user)
	rpc(t, f, "", "CreatePasswordResetLink", body, 401, nil)
	rpc(t, f, userCookie, "CreatePasswordResetLink", fmt.Sprintf(`{"id":"%d"}`, f.admin), 403, nil)
	rpc(t, f, adminCookie, "CreatePasswordResetLink", `{"id":"abc"}`, 400, nil)
	rpc(t, f, adminCookie, "CreatePasswordResetLink", `{"id":"9223372036854775807"}`, 404, nil)
	link := new(v1.CreatePasswordResetLinkResponse)
	rpc(t, f, adminCookie, "CreatePasswordResetLink", body, 200, link)
	parsed, err := url.Parse(link.GetUrl())
	must(t, err)
	if parsed.Scheme != "https" || parsed.Host != "stats.example.test" || parsed.Path != "/reset-password" ||
		parsed.RawQuery != "" || len(parsed.Fragment) != 43 {
		t.Fatalf("reset link %q", link.GetUrl())
	}
	if until := time.Until(link.GetExpiresAt().AsTime()); until <= 0 || until > localauth.ResetLinkLifetime {
		t.Fatalf("link expires in %s", until)
	}
	account, err := localauth.New(f.db).InspectReset(t.Context(), parsed.Fragment)
	must(t, err)
	if account.DisplayName != "Listener" {
		t.Fatalf("link belongs to %+v", account)
	}
}
