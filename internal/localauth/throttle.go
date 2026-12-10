package localauth

import (
	"sync"
	"time"
)

const (
	// Failures allowed per username before sign-in attempts are delayed.
	freeFailures = 5
	firstDelay   = 30 * time.Second
	maxDelay     = 15 * time.Minute
	// A username's failures are forgotten after this long without one.
	failureMemory = time.Hour
	// Bound the memory used by attempts against unknown usernames.
	maxTrackedUsernames = 10_000
)

// throttle delays sign-in for a username after repeated failures. The delay
// doubles with each further failure up to maxDelay. A success clears it.
type throttle struct {
	mu      sync.Mutex
	entries map[string]*failures
}

type failures struct {
	count int
	last  time.Time
	until time.Time
}

func newThrottle() *throttle {
	return &throttle{entries: map[string]*failures{}}
}

// wait returns how long the username must wait before another attempt.
func (t *throttle) wait(username string, now time.Time) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry := t.entries[username]
	if entry == nil || !now.Before(entry.until) {
		return 0
	}
	return entry.until.Sub(now)
}

func (t *throttle) fail(username string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry := t.entries[username]
	if entry == nil || now.Sub(entry.last) > failureMemory {
		if len(t.entries) >= maxTrackedUsernames {
			t.prune(now)
		}
		entry = &failures{}
		t.entries[username] = entry
	}
	entry.count++
	entry.last = now
	if entry.count >= freeFailures {
		delay := firstDelay
		for range entry.count - freeFailures {
			if delay >= maxDelay {
				break
			}
			delay *= 2
		}
		entry.until = now.Add(min(delay, maxDelay))
	}
}

func (t *throttle) succeed(username string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.entries, username)
}

func (t *throttle) prune(now time.Time) {
	for username, entry := range t.entries {
		if now.Sub(entry.last) > failureMemory && !now.Before(entry.until) {
			delete(t.entries, username)
		}
	}
	// Keep the newest entries when every tracked username is still active.
	for len(t.entries) >= maxTrackedUsernames {
		var oldest string
		var oldestAt time.Time
		for username, entry := range t.entries {
			if oldest == "" || entry.last.Before(oldestAt) {
				oldest, oldestAt = username, entry.last
			}
		}
		delete(t.entries, oldest)
	}
}
