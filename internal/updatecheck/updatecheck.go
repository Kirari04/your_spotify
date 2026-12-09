// Package updatecheck looks up the newest stable release of the app on GitHub.
package updatecheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// LatestReleaseURL returns the newest release that is neither a draft nor
	// a prerelease.
	LatestReleaseURL = "https://api.github.com/repos/Kirari04/your_spotify/releases/latest"
	userAgent        = "YourSpotify (https://github.com/Kirari04/your_spotify)"

	checkInterval  = 12 * time.Hour
	retryInterval  = time.Hour
	requestTimeout = 15 * time.Second
	maxBody        = 1 << 20
)

var stableVersion = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)$`)

// Release is a published stable release.
type Release struct {
	Version     string // Without a leading "v".
	URL         string
	PublishedAt time.Time
}

// Status is what the checker knows about the newest release.
type Status struct {
	Release   Release   // Zero until a check succeeds.
	CheckedAt time.Time // The last successful check.
	FailedAt  time.Time // The last attempt, when it failed.
}

type Checker struct {
	http   *http.Client
	url    string
	logger *slog.Logger
	now    func() time.Time

	mu     sync.Mutex
	status Status
}

// New returns a checker for the release feed at url. A nil client uses
// http.DefaultClient.
func New(client *http.Client, url string, logger *slog.Logger) *Checker {
	if client == nil {
		client = http.DefaultClient
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Checker{http: client, url: url, logger: logger, now: time.Now}
}

// Status returns the result of the latest checks.
func (c *Checker) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// Run checks at once and then twice a day, retrying hourly after a failure,
// until ctx ends.
func (c *Checker) Run(ctx context.Context) {
	for {
		wait := checkInterval
		if err := c.Check(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			c.logger.WarnContext(ctx, "could not check for a newer release", "error", err)
			wait = retryInterval
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// Check fetches the newest release once and records the outcome.
func (c *Checker) Check(ctx context.Context) error {
	release, err := c.fetch(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.status.FailedAt = c.now()
		return err
	}
	c.status = Status{Release: release, CheckedAt: c.now()}
	return nil
}

func (c *Checker) fetch(ctx context.Context) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgent)
	res, err := c.http.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxBody))
		return Release{}, fmt.Errorf("release feed answered %s", res.Status)
	}
	return parseRelease(io.LimitReader(res.Body, maxBody))
}

// parseRelease reads a GitHub release and accepts only stable version tags.
func parseRelease(body io.Reader) (Release, error) {
	var payload struct {
		TagName     string    `json:"tag_name"`
		HTMLURL     string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
	}
	if err := json.NewDecoder(body).Decode(&payload); err != nil {
		return Release{}, fmt.Errorf("read release: %w", err)
	}
	if payload.Draft || payload.Prerelease {
		return Release{}, errors.New("release feed returned an unpublished release")
	}
	match := stableVersion.FindStringSubmatch(strings.TrimSpace(payload.TagName))
	if match == nil {
		return Release{}, fmt.Errorf("release tag %q is not a stable version", payload.TagName)
	}
	if !strings.HasPrefix(payload.HTMLURL, "https://github.com/") {
		return Release{}, fmt.Errorf("release link %q is not on GitHub", payload.HTMLURL)
	}
	return Release{Version: match[1], URL: payload.HTMLURL, PublishedAt: payload.PublishedAt}, nil
}
