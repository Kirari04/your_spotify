package stats

import (
	"cmp"
	"container/heap"
	"iter"
	"slices"
	"sort"
	"time"
)

type Session struct {
	Listens   []Listen
	ElapsedMS int64
}

// LongestSessions takes listens ordered by ascending timestamp. A gap greater
// than maxGap after the immediately preceding listen's end starts a session.
// Elapsed time spans the first start through the last end. Equal lengths keep
// their input order, and a nonpositive limit returns no results.
func LongestSessions(listens []Listen, maxGap time.Duration, limit int) []Session {
	return longestSessions(slices.Values(listens), listens, maxGap, limit)
}

// LongestSessionsSeq is LongestSessions over a single chronological pass. It
// reuses a buffer sized for the largest session seen and retains at most limit
// completed sessions. With a nonpositive limit it does not consume the sequence.
func LongestSessionsSeq(listens iter.Seq[Listen], maxGap time.Duration, limit int) []Session {
	return longestSessions(listens, nil, maxGap, limit)
}

// When source backs listens, rank using subslices and copy only the winners.
// Otherwise reuse one scratch buffer and copy a candidate when it enters the heap.
func longestSessions(listens iter.Seq[Listen], source []Listen, maxGap time.Duration, limit int) []Session {
	if limit <= 0 {
		return nil
	}

	var top sessionHeap
	var first, previous Listen
	var buffer []Listen
	start, end := 0, 0
	finish := func() {
		candidate := rankedSession{
			Session: Session{ElapsedMS: previous.PlayedAt.Sub(first.PlayedAt).Milliseconds() + previous.DurationMS},
			start:   start,
		}
		if len(top) == limit && compareSessions(candidate, top[0]) <= 0 {
			return
		}
		if source != nil {
			candidate.Listens = source[start:end]
		} else {
			candidate.Listens = slices.Clone(buffer)
		}
		if len(top) < limit {
			heap.Push(&top, candidate)
		} else {
			top[0] = candidate
			heap.Fix(&top, 0)
		}
	}
	for listen := range listens {
		if end == 0 {
			first = listen
		} else if startsSession(previous, listen, maxGap) {
			finish()
			buffer = buffer[:0]
			first, start = listen, end
		}
		if source == nil {
			buffer = append(buffer, listen)
		}
		previous = listen
		end++
	}
	if end == 0 {
		return nil
	}
	finish()

	slices.SortFunc(top, func(a, b rankedSession) int { return compareSessions(b, a) })
	result := make([]Session, len(top))
	for i, candidate := range top {
		result[i] = candidate.Session
		if source != nil {
			result[i].Listens = slices.Clone(candidate.Listens)
		}
	}
	return result
}

func startsSession(previous, next Listen, maxGap time.Duration) bool {
	return next.PlayedAt.Sub(previous.PlayedAt)-time.Duration(previous.DurationMS)*time.Millisecond > maxGap
}

type SessionSummary struct {
	Start     time.Time
	ElapsedMS int64
	Counts
}

// SessionRanking keeps the longest sessions from a chronological stream. Only
// the active session and the requested summaries remain in memory.
type SessionRanking struct {
	maxGap   time.Duration
	limit    int
	active   SessionSummary
	previous Listen
	top      []SessionSummary
}

func NewSessionRanking(maxGap time.Duration, limit int) *SessionRanking {
	return &SessionRanking{maxGap: maxGap, limit: limit}
}

func (r *SessionRanking) Add(listen Listen) {
	if r.limit <= 0 {
		return
	}
	if r.active.Plays > 0 && startsSession(r.previous, listen, r.maxGap) {
		r.finish()
	}
	if r.active.Plays == 0 {
		r.active.Start = listen.PlayedAt
	}
	r.active.Counts = r.active.Counts.add(listen.counts())
	r.active.ElapsedMS = listen.PlayedAt.Sub(r.active.Start).Milliseconds() + listen.DurationMS
	r.previous = listen
}

// Finish completes the final session and returns summaries in ranked order.
func (r *SessionRanking) Finish() []SessionSummary {
	if r.active.Plays > 0 {
		r.finish()
	}
	return r.top
}

func (r *SessionRanking) finish() {
	index := sort.Search(len(r.top), func(i int) bool {
		return r.top[i].ElapsedMS < r.active.ElapsedMS
	})
	if index < r.limit {
		if len(r.top) == r.limit {
			r.top = r.top[:r.limit-1]
		}
		r.top = slices.Insert(r.top, index, r.active)
	}
	r.active = SessionSummary{}
}

type rankedSession struct {
	Session
	start int
}

// The heap keeps the worst retained session first, with later starts losing ties.
func compareSessions(a, b rankedSession) int {
	return cmp.Or(cmp.Compare(a.ElapsedMS, b.ElapsedMS), cmp.Compare(b.start, a.start))
}

type sessionHeap []rankedSession

func (h sessionHeap) Len() int           { return len(h) }
func (h sessionHeap) Less(i, j int) bool { return compareSessions(h[i], h[j]) < 0 }
func (h sessionHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *sessionHeap) Push(x any)        { *h = append(*h, x.(rankedSession)) }

func (h *sessionHeap) Pop() any {
	last := len(*h) - 1
	x := (*h)[last]
	(*h)[last] = rankedSession{}
	*h = (*h)[:last]
	return x
}
