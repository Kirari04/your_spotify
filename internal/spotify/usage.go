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

	// DefaultDailyBudget and DefaultHourlyBudget are conservative guesses.
	// Spotify does not publish its quotas, and the requests of other apps
	// that share the client ID also count, so no value guarantees avoiding a
	// block.
	DefaultDailyBudget  = 4500
	DefaultHourlyBudget = 300
	BudgetResumeRoom    = 250
	// MinHourlyBudget keeps the resume room of the hourly allowance above one request.
	MinHourlyBudget = 50
	ResumeMargin    = 5 * time.Minute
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

// RecentBucketSize is the width of the persisted buckets that count attempts
// for the rolling hour.
const RecentBucketSize = 5 * time.Minute

// RecentBucket counts the attempts from every source sent in the
// RecentBucketSize interval that begins at Start.
type RecentBucket struct {
	Start time.Time
	Total int
}

// RecentCutoff is the start of the oldest bucket that still counts toward the
// rolling hour at now. The bucket that contains now minus one hour counts in
// full, so the window covers between 60 and 65 minutes and never misses an
// attempt from the last 60 minutes.
func RecentCutoff(now time.Time) time.Time {
	return now.UTC().Add(-time.Hour).Truncate(RecentBucketSize)
}

// BudgetRecords are the persisted limits and counts that CalculateBudget checks.
type BudgetRecords struct {
	Limits BudgetLimits
	// Hours are the UTC hour buckets of the daily window.
	Hours []UsageHour
	// Recent are the buckets of the rolling hour.
	Recent []RecentBucket
}

// BudgetLimits are the background allowances. Zero selects the default.
type BudgetLimits struct {
	Daily  int
	Hourly int
}

func (l BudgetLimits) withDefaults() BudgetLimits {
	if l.Daily <= 0 {
		l.Daily = DefaultDailyBudget
	}
	if l.Hourly <= 0 {
		l.Hourly = DefaultHourlyBudget
	}
	return l
}

// BudgetWindow names the allowance that paused background requests.
type BudgetWindow string

const (
	BudgetDaily  BudgetWindow = "daily"
	BudgetHourly BudgetWindow = "hourly"
)

type BudgetUsage struct {
	Budget     int // Daily limit
	Used       int // Attempts from every source in the daily window
	Background int
	// HourlyBudget limits the attempts from every source in the rolling hour.
	HourlyBudget int
	// HourlyUsed counts the attempts in the buckets from RecentCutoff on,
	// which include every attempt from the last 60 minutes.
	HourlyUsed int
	// Exhausted is empty while background requests can be sent. If both
	// allowances are exhausted, it names the one with the longer wait.
	Exhausted BudgetWindow
	// Until is when an exhausted allowance has room for a waiting job again.
	Until time.Time
}

// HourlyResumeRoom is the room an exhausted hourly allowance must regain
// before background work resumes, so paused jobs do not resume one request
// at a time.
func HourlyResumeRoom(hourly int) int {
	return max(hourly/10, 1)
}

// HasRoom reports whether both allowances have resume room.
func (u BudgetUsage) HasRoom() bool {
	return u.dailyRoom() && u.hourlyRoom()
}

func (u BudgetUsage) dailyRoom() bool {
	return u.Used <= max(u.Budget-BudgetResumeRoom, 0)
}

func (u BudgetUsage) hourlyRoom() bool {
	return u.HourlyUsed <= max(u.HourlyBudget-HourlyResumeRoom(u.HourlyBudget), 0)
}

// CanResume reports whether background work that paused because window was
// exhausted may resume before the retry time recorded at the pause. Neither
// allowance may be exhausted, and the paused window must have regained its
// resume room, so work does not resume one request at a time. The other
// window only needs to have room for a request. An empty window is a pause
// recorded without its window, which needs resume room in both windows.
//
// The recorded retry time is when the paused window regains resume room
// without further attempts, so workers resume at that time, or earlier
// when CanResume allows it, for example after an administrator raises the
// limit of the paused window.
func (u BudgetUsage) CanResume(window BudgetWindow) bool {
	if u.Exhausted != "" {
		return false
	}
	switch window {
	case BudgetHourly:
		return u.hourlyRoom()
	case BudgetDaily:
		return u.dailyRoom()
	default:
		return u.HasRoom()
	}
}

// CalculateBudget checks the background allowances against every attempt.
//
// The daily window includes the current hour and the previous 24 UTC
// buckets. The rolling hour counts the RecentBucketSize buckets from
// RecentCutoff on. Both windows round outward, so they can overcount but not
// undercount the attempts in the last 24 hours or 60 minutes.
//
// Until is set for an exhausted allowance. It is when enough buckets leave
// the window to give a waiting job resume room, assuming no new attempts.
func CalculateBudget(records BudgetRecords, now time.Time) BudgetUsage {
	limits := records.Limits.withDefaults()
	now = now.UTC()
	current := now.Truncate(time.Hour)
	oldest := current.Add(-24 * time.Hour)
	usage := BudgetUsage{Budget: limits.Daily, HourlyBudget: limits.Hourly}
	inWindow := make([]UsageHour, 0, len(records.Hours))
	for _, hour := range records.Hours {
		if hour.Hour.Before(oldest) || hour.Hour.After(current) {
			continue
		}
		inWindow = append(inWindow, hour)
		usage.Used += hour.Total
		usage.Background += hour.Background
	}

	// Attempts recorded with a later clock still count, so a clock step
	// backwards does not free the allowance.
	cutoff := RecentCutoff(now)
	recent := make([]RecentBucket, 0, len(records.Recent))
	for _, bucket := range records.Recent {
		if bucket.Start.Before(cutoff) {
			continue
		}
		recent = append(recent, bucket)
		usage.HourlyUsed += bucket.Total
	}
	if usage.HourlyUsed >= limits.Hourly {
		slices.SortFunc(recent, func(a, b RecentBucket) int { return a.Start.Compare(b.Start) })
		target := max(limits.Hourly-HourlyResumeRoom(limits.Hourly), 0)
		left := usage.HourlyUsed
		for _, bucket := range recent {
			if left <= target {
				break
			}
			left -= bucket.Total
			// RecentCutoff passes the bucket one hour after it ends.
			usage.Until = bucket.Start.UTC().Add(time.Hour + RecentBucketSize)
		}
		usage.Exhausted = BudgetHourly
	}

	if usage.Used >= limits.Daily {
		slices.SortFunc(inWindow, func(a, b UsageHour) int { return a.Hour.Compare(b.Hour) })
		target := max(limits.Daily-BudgetResumeRoom, 0)
		left := usage.Used
		var until time.Time
		for _, hour := range inWindow {
			if left <= target {
				break
			}
			left -= hour.Total
			until = hour.Hour.UTC().Add(25 * time.Hour)
		}
		// Report the longer wait if both allowances are exhausted.
		if !until.Before(usage.Until) {
			usage.Exhausted, usage.Until = BudgetDaily, until
		}
	}
	return usage
}

type RequestStore interface {
	// LoadBlock restores the persisted instance-wide block before sending any requests.
	LoadBlock(context.Context) (Block, error)
	// ReadBudget returns the limits (zero for a default), the hour buckets
	// from 24 hours before the hour of now through that hour, and the recent
	// buckets from RecentCutoff(now) on. It must honor ctx so a stalled read
	// releases the serialized queue.
	ReadBudget(ctx context.Context, now time.Time) (BudgetRecords, error)
	// RecordRequest counts one sent attempt and persists its block, if present.
	// An implementation should update the hour and recent counts and the block
	// in one transaction and retain the later block if one is already stored.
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
