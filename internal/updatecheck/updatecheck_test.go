package updatecheck

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseReleaseAcceptsStableTags(t *testing.T) {
	published := "2026-12-01T10:00:00Z"
	for _, tag := range []string{"2.2.0", "v2.2.0"} {
		release, err := parseRelease(strings.NewReader(`{"tag_name":"` + tag + `","html_url":"https://github.com/Kirari04/your_spotify/releases/tag/` + tag + `","published_at":"` + published + `"}`))
		if err != nil {
			t.Fatalf("%s: %v", tag, err)
		}
		if release.Version != "2.2.0" || !strings.HasSuffix(release.URL, tag) || !release.PublishedAt.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
			t.Fatalf("%s: unexpected release %+v", tag, release)
		}
	}
}

func TestParseReleaseRejectsUnexpectedReleases(t *testing.T) {
	for name, body := range map[string]string{
		"prerelease tag": `{"tag_name":"2.2.0-rc.1","html_url":"https://github.com/a/b"}`,
		"prerelease":     `{"tag_name":"2.2.0","prerelease":true,"html_url":"https://github.com/a/b"}`,
		"draft":          `{"tag_name":"2.2.0","draft":true,"html_url":"https://github.com/a/b"}`,
		"other link":     `{"tag_name":"2.2.0","html_url":"https://example.com/release"}`,
		"not json":       `<html>`,
	} {
		if _, err := parseRelease(strings.NewReader(body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestCheckKeepsLastReleaseAfterFailure(t *testing.T) {
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" || r.Header.Get("Accept") != "application/vnd.github+json" {
			t.Errorf("missing GitHub headers: %v", r.Header)
		}
		if fail.Load() {
			http.Error(w, "rate limited", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"2.2.0","html_url":"https://github.com/Kirari04/your_spotify/releases/tag/2.2.0","published_at":"2026-12-01T10:00:00Z"}`))
	}))
	defer server.Close()
	checker := New(server.Client(), server.URL, nil)
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	checker.now = func() time.Time { return now }

	if status := checker.Status(); !status.CheckedAt.IsZero() || status.Release.Version != "" {
		t.Fatalf("status before the first check: %+v", status)
	}
	if err := checker.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	checked := now
	now = now.Add(time.Hour)
	fail.Store(true)
	if err := checker.Check(t.Context()); err == nil {
		t.Fatal("expected a failed check")
	}
	status := checker.Status()
	if status.Release.Version != "2.2.0" || !status.CheckedAt.Equal(checked) || !status.FailedAt.Equal(now) {
		t.Fatalf("status after a failure: %+v", status)
	}
	fail.Store(false)
	if err := checker.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if status := checker.Status(); !status.FailedAt.IsZero() || !status.CheckedAt.Equal(now) {
		t.Fatalf("status after recovering: %+v", status)
	}
}
