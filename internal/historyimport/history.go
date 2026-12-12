// Package historyimport plans and runs imports of Spotify streaming history.
package historyimport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Format string

const (
	Privacy  Format = "privacy"
	Extended Format = "full-privacy"

	MinPlayMS         = 30_000
	PrivacyDuplicate  = time.Minute
	ExtendedDuplicate = 30 * time.Second
	DefaultBatchSize  = 20
	// MaxPlanningRows bounds new in-memory Extended plans and their snapshots.
	MaxPlanningRows = 500_000
)

type Job struct {
	ID, UserID string
	Format     Format
	// Claim is the scheduler's durable token for a managed upload.
	Claim string
}

var (
	ErrClaimLost      = errors.New("history import claim is no longer active")
	ErrTemporary      = errors.New("temporary history import failure")
	ErrSearchMismatch = errors.New("no reliable match among Spotify search results")
	ErrSearchRejected = errors.New("Spotify rejected the history import search")
	ErrPlanningLimit  = errors.New("extended history exceeds the import planning limit")
)

const (
	UploadPrefix = "upload-"
	// MaxUploadFiles bounds the files of one import. Clients send them in
	// several bounded requests.
	MaxUploadFiles = 200
)

func UploadFileName(index int) string {
	return fmt.Sprintf("%02d.json", index+1)
}

func ManagedUploadName(name string) bool {
	suffix, ok := strings.CutPrefix(name, UploadPrefix)
	return ok && len(suffix) >= 26 && strings.IndexFunc(suffix, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= '2' && r <= '7')
	}) < 0
}

// Track describes the played release. ID may differ from the requested ID
// when Spotify relinks a track. The writer resolves canonical identity while
// preserving these album, artist and duration facts on the listen.
type Track struct {
	ID, Name, AlbumID, ISRC string
	ArtistIDs               []string // in credit order, with the primary artist first
	DurationMS              int64
}

type Candidate struct {
	Track       Track
	RequestedID string // Extended export ID, empty for Privacy searches
	PlayedAtMS  int64  // UTC Unix milliseconds
}

func DuplicateWindow(format Format) time.Duration {
	if format == Privacy {
		return PrivacyDuplicate
	}
	return ExtendedDuplicate
}

// WithinDuplicateWindow takes Unix millisecond timestamps. A listen on the
// boundary does not count as a duplicate.
func WithinDuplicateWindow(a, b int64, window time.Duration) bool {
	return abs(a-b) < window.Milliseconds()
}

// Duplicates reports whether an existing listen matches a candidate after
// canonicalization. Call it for stored listens and earlier accepted candidates.
func (c Candidate) Duplicates(existing StoredListen, canonicalID string, format Format) bool {
	id := existing.TrackID
	return id != "" && (id == canonicalID || id == c.Track.ID || id == c.RequestedID) &&
		WithinDuplicateWindow(c.PlayedAtMS, existing.PlayedAtMS, DuplicateWindow(format))
}

type Checkpoint struct {
	Validated bool
	TotalRows int64
	NextRow   int64 // first unprocessed row across the ordered uploads
	NextMove  int   // first unapplied move in the retained Extended plan
	Done      bool
}

type Batch struct {
	Before, After Checkpoint
	Moves         []ListenMove
	Candidates    []Candidate
	// SourceRanges records the timestamp span of each validated music file,
	// including rows that match existing listens.
	SourceRanges map[int]SourceRange
}

type SourceRange struct {
	FirstMS, LastMS int64
}

// Sink is the only writer of listens and progress. Commit compares Before
// with the persisted checkpoint and commits After, catalog changes, and
// accepted listens/moves in one short transaction. A zero checkpoint means
// the job has never committed. On error the caller reloads before retrying.
//
// Resolve canonical IDs at commit time. In order, reject candidates with no
// primary artist or with a stored (including removed) or already accepted
// listen that matches Candidate.Duplicates. Apply moves only if the listen
// still belongs to the user, remains at FromMS, and has no same-track
// neighbor within ExtendedDuplicate of ToMS. The sink owns recording first-listened time and
// applying current visibility settings. No network or upload I/O in Commit.
type Sink interface {
	Checkpoint(context.Context, Job) (Checkpoint, error)
	Commit(context.Context, Job, Batch) error
}

type PlanningQuery struct {
	FromMS, ToMS int64 // inclusive bounds
	TrackIDs     []string
	ExportTimes  []int64 // both reported and corrected times, sorted and unique
}

type PlanningState struct {
	Listens      []StoredListen
	Tracks       map[string]StoredTrack
	NewestPolled map[string]bool // protected listen IDs
}

// Planner is required for Extended only. Read includes removed listens and
// returns recording metadata for TrackIDs and all returned listens, including
// merge targets and any locally cached ISRCs. Protect up to the latest 50
// polled listens. Legacy rows without provenance at an exact ExportTimes
// timestamp are excluded when inferring this set.
//
// SavePlan durably publishes a complete plan before any batch can use it. It
// is put-if-absent and returns the winning plan if another worker published
// first. Keep the plan and the immutable, ordered uploads until completion.
// These operations run outside the listen write transaction.
type Planner interface {
	ReadPlanningState(context.Context, Job, PlanningQuery) (PlanningState, error)
	LoadPlan(context.Context, Job) (*Plan, error)
	SavePlan(context.Context, Job, Plan) (Plan, error)
}

type Lookup struct {
	ID            string // Extended track lookup when nonempty
	Title, Artist string // Original Privacy fields, even when searching with shorter terms
	Fallback      bool
}

// Resolver is an import-priority, budget-aware Spotify adapter. Resolve
// returns nil, nil for a definite miss. Extended lookups may use reusable
// catalog entries before calling Spotify. Prepare stages any additional album,
// artist or catalog information the sink needs before its write transaction.
// The staged data must still be available after a worker restarts.
// Both methods receive the job context for token refresh and cancellation.
// An adapter with multiple enrichment requests should retain intermediate
// successes so that a budget pause can make progress on the next attempt.
type Resolver interface {
	Resolve(context.Context, Job, Lookup) (*Track, error)
	Prepare(context.Context, Job, Track) error
}

// ResolutionCache is scoped to one job and durable across worker restarts.
// found is true for cached misses too. Prepared records a successful Prepare
// so a pause after lookup or enrichment never repeats a completed request.
// Updates to a key must not clear an already persisted Prepared flag.
type ResolutionCache interface {
	LoadResolution(context.Context, Job, Lookup) (Resolution, bool, error)
	SaveResolution(context.Context, Job, Lookup, Resolution) error
}

type Resolution struct {
	Track    *Track
	Prepared bool `json:"-"` // The cache persists this separately from immutable lookup data.
	Mismatch bool // A broader search cannot resolve competing results.
}

type PauseReason string

const (
	RateLimited      PauseReason = "rate_limited"
	BudgetExceeded   PauseReason = "budget_exceeded"
	ReauthRequired   PauseReason = "reauth_required"
	TemporaryFailure PauseReason = "temporary_failure"
)

// Pause is returned by a Spotify adapter (possibly wrapped). The scheduler
// can resume rate and budget waits at or after Until and reauthorization
// waits after credentials change. A canceled context stops the worker at its
// durable checkpoint, including when a user pauses a job.
type Pause struct {
	Reason PauseReason
	Until  time.Time
	Cause  error
}

func (p *Pause) Error() string {
	if p.Cause != nil {
		return fmt.Sprintf("history import paused (%s): %v", p.Reason, p.Cause)
	}
	return fmt.Sprintf("history import paused (%s)", p.Reason)
}

func (p *Pause) Unwrap() error { return p.Cause }

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
