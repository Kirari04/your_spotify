package spotify

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

func TestProfileImage(t *testing.T) {
	small := Image{URL: "https://i.scdn.co/image/small", Width: 64, Height: 64}
	large := Image{URL: "https://i.scdn.co/image/large", Width: 300, Height: 300}
	huge := Image{URL: "https://i.scdn.co/image/huge", Width: 640, Height: 640}
	unsized := Image{URL: "https://platform-lookaside.fbsbx.com/platform/profilepic/?asid=1&ext=1&hash=x"}
	for _, tc := range []struct {
		name   string
		images []Image
		want   string
	}{
		{"no images", nil, ""},
		{"smallest that fits", []Image{huge, small, large}, large.URL},
		{"only small", []Image{small}, small.URL},
		{"largest of small ones", []Image{small, {URL: "https://i.scdn.co/image/mid", Width: 120, Height: 160}}, "https://i.scdn.co/image/mid"},
		{"unknown size before too small", []Image{small, unsized}, unsized.URL},
		{"known fit before unknown size", []Image{unsized, large}, large.URL},
		{"narrow edge decides", []Image{{URL: "https://i.scdn.co/image/wide", Width: 900, Height: 100}, large}, large.URL},
		{"skips unusable URLs", []Image{{URL: "http://i.scdn.co/image/plain", Width: 300, Height: 300}, {URL: "javascript:alert(1)", Width: 300, Height: 300}, {URL: "", Width: 300, Height: 300}, small}, small.URL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ProfileImage(tc.images, ProfileImageSize); got != tc.want {
				t.Fatalf("ProfileImage = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestImageURLExpiry(t *testing.T) {
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	hex := strconv.FormatInt(at.Unix(), 16)
	dec := strconv.FormatInt(at.Unix(), 10)
	for _, tc := range []struct {
		url string
		ok  bool
	}{
		{"https://scontent-fra3-1.xx.fbcdn.net/v/t1.30497-1/p320x320/1.jpg?_nc_cat=1&oh=abc&oe=" + hex, true},
		{"https://platform-lookaside.fbsbx.com/platform/profilepic/?asid=1&height=300&width=300&ext=" + dec + "&hash=abc", true},
		{"https://i.scdn.co/image/ab6775700000ee85?oe=" + hex, false},
		{"https://evilfbcdn.net/1.jpg?oe=" + hex, false},
		{"https://scontent.xx.fbcdn.net/1.jpg", false},
		{"https://scontent.xx.fbcdn.net/1.jpg?oe=zz", false},
		{"", false},
	} {
		got, ok := ImageURLExpiry(tc.url)
		if ok != tc.ok || (ok && !got.Equal(at)) {
			t.Errorf("ImageURLExpiry(%q) = %v, %v", tc.url, got, ok)
		}
	}
}

func TestProfileRefreshDue(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	stable := "https://i.scdn.co/image/large"
	signed := func(expires time.Time) string {
		return "https://scontent.xx.fbcdn.net/1.jpg?oe=" + strconv.FormatInt(expires.Unix(), 16)
	}
	for _, tc := range []struct {
		name      string
		checkedAt time.Time
		url       string
		want      bool
	}{
		{"never read", time.Time{}, "", true},
		{"recent stable picture", now.Add(-23 * time.Hour), stable, false},
		{"recent without picture", now.Add(-time.Hour), "", false},
		{"daily refresh", now.Add(-ProfileRefreshInterval), stable, true},
		{"clock moved back", now.Add(time.Hour), stable, true},
		{"signed URL far from expiry", now.Add(-2 * time.Hour), signed(now.Add(48 * time.Hour)), false},
		{"signed URL about to expire", now.Add(-2 * time.Hour), signed(now.Add(30 * time.Minute)), true},
		{"signed URL expired", now.Add(-2 * time.Hour), signed(now.Add(-time.Hour)), true},
		{"expired URL just read again", now.Add(-10 * time.Minute), signed(now.Add(-time.Hour)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ProfileRefreshDue(tc.checkedAt, tc.url, now); got != tc.want {
				t.Fatalf("ProfileRefreshDue = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCurrentImageURL(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	expired := "https://scontent.xx.fbcdn.net/1.jpg?oe=" + strconv.FormatInt(now.Unix(), 16)
	live := "https://scontent.xx.fbcdn.net/1.jpg?oe=" + strconv.FormatInt(now.Add(time.Minute).Unix(), 16)
	for url, want := range map[string]string{expired: "", live: live, "https://i.scdn.co/image/a": "https://i.scdn.co/image/a", "": ""} {
		if got := CurrentImageURL(url, now); got != want {
			t.Errorf("CurrentImageURL(%q) = %q, want %q", url, got, want)
		}
	}
}

type savedProfile struct {
	userID, imageURL string
	checkedAt        time.Time
}

type profileMemory struct {
	saved []savedProfile
}

func (m *profileMemory) SaveProfileImage(_ context.Context, userID, imageURL string, checkedAt time.Time) error {
	m.saved = append(m.saved, savedProfile{userID, imageURL, checkedAt})
	return nil
}

func TestPollerRefreshesDueProfilesThroughQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &requestMemory{}
		profileStatus := http.StatusOK
		q := testQueue(t, store, func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case apiBase + "/me/player/recently-played?limit=50":
				return jsonResponse(200, `{"items":[]}`), nil
			case apiBase + "/me":
				if profileStatus != http.StatusOK {
					return jsonResponse(profileStatus, `{}`), nil
				}
				return jsonResponse(200, `{"id":"user","images":[{"url":"https://i.scdn.co/image/small","width":64,"height":64},{"url":"https://i.scdn.co/image/large","width":300,"height":300}]}`), nil
			}
			t.Errorf("unexpected URL: %s", req.URL)
			return jsonResponse(404, `{}`), nil
		}, 0)
		client := testClient(q, &credentialMemory{credentials: Credentials{AccessToken: "live", ExpiresAt: time.Now().Add(48 * time.Hour)}})
		profiles := &profileMemory{}
		poll := &pollMemory{accounts: []PollAccount{{UserID: "user"}}}
		poller := NewPoller(client, poll, false, slog.New(slog.DiscardHandler)).RefreshProfiles(client, profiles)

		if err := poller.pollOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(profiles.saved) != 1 || profiles.saved[0].userID != "user" ||
			profiles.saved[0].imageURL != "https://i.scdn.co/image/large" || !profiles.saved[0].checkedAt.Equal(time.Now()) {
			t.Fatalf("saved profiles = %+v", profiles.saved)
		}
		if last := store.events[len(store.events)-1]; last.Source != SourcePolling || last.Endpoint != "/me" {
			t.Fatalf("profile request event = %+v", last)
		}

		// A current profile is not read again.
		poll.accounts[0].ImageURL, poll.accounts[0].ProfileCheckedAt = profiles.saved[0].imageURL, profiles.saved[0].checkedAt
		requests := len(store.events)
		time.Sleep(idleInterval)
		if err := poller.pollOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(store.events) != requests+1 || len(profiles.saved) != 1 {
			t.Fatalf("current profile was read again: %d requests, %d saves", len(store.events)-requests, len(profiles.saved))
		}

		// A failed read keeps the stored picture and waits before retrying.
		time.Sleep(ProfileRefreshInterval)
		profileStatus = http.StatusForbidden
		if err := poller.pollOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		requests = len(store.events)
		time.Sleep(idleInterval)
		if err := poller.pollOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(store.events) != requests+1 || len(profiles.saved) != 1 {
			t.Fatalf("failed profile read retried early: %d requests, %d saves", len(store.events)-requests, len(profiles.saved))
		}
		time.Sleep(profileRetryInterval)
		profileStatus = http.StatusOK
		if err := poller.pollOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(profiles.saved) != 2 {
			t.Fatalf("profile was not read after the retry delay: %+v", profiles.saved)
		}
	})
}

func TestAccountProfileRejectsAnotherAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := testQueue(t, &requestMemory{}, func(*http.Request) (*http.Response, error) {
			return jsonResponse(200, `{"id":"someone-else"}`), nil
		}, 0)
		client := testClient(q, &credentialMemory{credentials: Credentials{AccessToken: "live", ExpiresAt: time.Now().Add(time.Hour)}})
		if _, err := client.AccountProfile(t.Context(), "user"); !errors.Is(err, errInvalidResponse) {
			t.Fatalf("AccountProfile error = %v", err)
		}
	})
}
