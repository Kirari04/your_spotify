package spotify

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Source string

const (
	SourcePolling Source = "polling"
	SourceImport  Source = "import"
	SourceISRC    Source = "isrc"
	SourceCatalog Source = "catalog"
	SourceAlbums  Source = "albums"
	SourceAuth    Source = "auth"
	// SourcePlayer covers the in-app player: playback reads, commands and queueing.
	SourcePlayer Source = "player"
	SourceOther  Source = "other"

	DefaultDailyBudget = 4500
	BudgetResumeRoom   = 250
	ResumeMargin       = 5 * time.Minute
)

type Outcome string

const (
	OutcomeOK          Outcome = "ok"
	OutcomeRetried429  Outcome = "retried429"
	OutcomeBan         Outcome = "ban"
	OutcomeQuota       Outcome = "quota"
	OutcomeError       Outcome = "error"
	OutcomeClientError Outcome = "clientError"
)

// Block is a global ban or quota block. A zero Until represents no block.
type Block struct {
	Until time.Time
	Kind  Outcome // OutcomeBan or OutcomeQuota
}

type LimitDetails struct {
	RetryAfter string
	Body       string
	GaveUp     bool
	Block      Block
}

type RequestEvent struct {
	SentAt   time.Time
	Source   Source
	Outcome  Outcome
	Endpoint string
	Limit    *LimitDetails
}

// UsageHour describes a single UTC hour. Total includes attempts from every source.
type UsageHour struct {
	Hour       time.Time
	Total      int
	Background int // Attempts with a budget-checked source.
}

type BudgetUsage struct {
	Budget     int
	Used       int
	Background int
	Until      time.Time
}

// CalculateBudget includes the current hour and the previous 24 UTC buckets.
// Until is when enough of those buckets expire to give a waiting job room.
func CalculateBudget(hours []UsageHour, now time.Time, budget int) BudgetUsage {
	if budget <= 0 {
		budget = DefaultDailyBudget
	}
	current := now.UTC().Truncate(time.Hour)
	oldest := current.Add(-24 * time.Hour)
	usage := BudgetUsage{Budget: budget}
	inWindow := make([]UsageHour, 0, len(hours))
	for _, hour := range hours {
		if hour.Hour.Before(oldest) || hour.Hour.After(current) {
			continue
		}
		inWindow = append(inWindow, hour)
		usage.Used += hour.Total
		usage.Background += hour.Background
	}
	slices.SortFunc(inWindow, func(a, b UsageHour) int { return a.Hour.Compare(b.Hour) })
	target := max(budget-BudgetResumeRoom, 0)
	left := usage.Used
	for _, hour := range inWindow {
		if left < budget && left <= target {
			break
		}
		left -= hour.Total
		usage.Until = hour.Hour.UTC().Add(25 * time.Hour)
	}
	return usage
}

type RequestStore interface {
	// LoadBlock restores the persisted instance-wide block before sending any requests.
	LoadBlock(context.Context) (Block, error)
	// ReadBudget returns the limit (zero for the default) and buckets with inclusive
	// bounds. It must honor ctx so a stalled read releases the serialized queue.
	ReadBudget(ctx context.Context, from, through time.Time) (dailyLimit int, hours []UsageHour, err error)
	// RecordRequest counts one sent attempt and persists its block, if present.
	// An implementation should update the counts and block in one transaction
	// and retain the later block if one is already stored.
	RecordRequest(context.Context, RequestEvent) error
}

// IsBackground reports whether requests from this source are budget-checked.
func (source Source) IsBackground() bool {
	return source == SourceImport || source == SourceISRC || source == SourceCatalog
}

func normalizeSource(source Source) Source {
	switch source {
	case SourcePolling, SourceImport, SourceISRC, SourceCatalog, SourceAlbums, SourceAuth, SourcePlayer:
		return source
	default:
		return SourceOther
	}
}

var (
	userEndpoint = regexp.MustCompile(`/users/[^/]+`)
	spotifyID    = regexp.MustCompile(`^[a-zA-Z0-9]{22}$`)
)

func endpointOf(path string) string {
	path = userEndpoint.ReplaceAllString(path, "/users/{id}")
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if spotifyID.MatchString(part) {
			parts[i] = "{id}"
		}
	}
	return strings.Join(parts, "/")
}
