package stats

import (
	"cmp"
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
	if len(listens) == 0 || limit <= 0 {
		return nil
	}

	var sessions []Session
	start := 0
	for end := 1; end < len(listens); end++ {
		previous := listens[end-1]
		pause := listens[end].PlayedAt.Sub(previous.PlayedAt) - time.Duration(previous.DurationMS)*time.Millisecond
		if pause > maxGap {
			sessions = append(sessions, makeSession(listens[start:end]))
			start = end
		}
	}
	sessions = append(sessions, makeSession(listens[start:]))
	slices.SortStableFunc(sessions, func(a, b Session) int {
		return cmp.Compare(b.ElapsedMS, a.ElapsedMS)
	})

	sessions = sessions[:min(limit, len(sessions))]
	for i := range sessions {
		sessions[i].Listens = slices.Clone(sessions[i].Listens)
	}
	return slices.Clone(sessions)
}

func makeSession(listens []Listen) Session {
	last := listens[len(listens)-1]
	return Session{
		Listens:   listens,
		ElapsedMS: last.PlayedAt.Sub(listens[0].PlayedAt).Milliseconds() + last.DurationMS,
	}
}
