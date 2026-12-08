package stats

import (
	"cmp"
	"container/heap"
	"iter"
	"slices"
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
		pause := listen.PlayedAt.Sub(previous.PlayedAt) - time.Duration(previous.DurationMS)*time.Millisecond
		if end == 0 {
			first = listen
		} else if pause > maxGap {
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
