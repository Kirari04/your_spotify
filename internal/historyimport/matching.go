package historyimport

import (
	"context"
	"slices"
	"sort"
	"time"

	"github.com/Kirari04/your_spotify/internal/spotify"
)

const (
	onTimeMS          = int64(15 * time.Minute / time.Millisecond)
	lateMS            = int64(48 * time.Hour / time.Millisecond)
	moveMinMS         = int64(time.Minute / time.Millisecond)
	maxCandidates     = 20
	maxPlanCandidates = 2_000_000
	maxUnmatched      = 100
)

// ExportPlay contains the matching facts extracted from an Extended row.
// StoppedMS is the effective stop time, including any offline correction.
type ExportPlay struct {
	Row, ReportedMS, StoppedMS int64
	TrackID, ReasonEnd         string
	MSPlayed                   float64
}

type StoredListen struct {
	ID, TrackID string
	PlayedAtMS  int64
}

type StoredTrack struct {
	ISRC, MergedInto string
}

type ListenMove struct {
	ID           string
	FromMS, ToMS int64
}

type PlannedPlay struct {
	Row, PlayedAtMS int64
	TrackID         string
}

// Plan contains the global matches' consequences in deterministic order.
// Plays retain upload order and move destinations use corrected stop times.
type Plan struct {
	TotalRows       int64
	Plays           []PlannedPlay
	Moves           []ListenMove
	Matched         int
	UnmatchedCount  int
	OldestUnmatched []StoredListen
	SourceRanges    map[int]SourceRange
}

func recordingKey(tracks map[string]StoredTrack, id string) string {
	source := id
	seen := make(map[string]bool)
	for tracks[id].MergedInto != "" && !seen[id] {
		seen[id] = true
		next := tracks[id].MergedInto
		if _, ok := tracks[next]; !ok {
			break
		}
		id = next
	}
	isrc := spotify.NormalizeISRC(tracks[id].ISRC)
	if isrc == "" {
		isrc = spotify.NormalizeISRC(tracks[source].ISRC)
	}
	if isrc != "" {
		return "isrc:" + isrc
	}
	return "id:" + id
}

func repeatedPlays(plays []ExportPlay, keys []string) []bool {
	byKey := make(map[string][]int)
	for i, key := range keys {
		byKey[key] = append(byKey[key], i)
	}
	repeated := make([]bool, len(plays))
	for _, indices := range byKey {
		sort.SliceStable(indices, func(i, j int) bool {
			return plays[indices[i]].StoppedMS < plays[indices[j]].StoppedMS
		})
		kept := indices[0]
		for _, i := range indices[1:] {
			switch {
			case !WithinDuplicateWindow(plays[kept].StoppedMS, plays[i].StoppedMS, ExtendedDuplicate):
				kept = i
			case plays[i].MSPlayed > plays[kept].MSPlayed:
				repeated[kept] = true
				kept = i
			default:
				repeated[i] = true
			}
		}
	}
	return repeated
}

type keyedTime struct {
	index int
	key   string
	time  int64
}

type pair struct {
	play, listen int
	distance     int64
}

// appendNearest adds up to maxCandidates within the inclusive offset window.
// It walks the two sides from closest to farthest, preserving the original
// order of equal timestamps. A dense window need not be scanned or sorted.
func appendNearest(found []pair, play keyedTime, list []keyedTime, lo, hi int64) []pair {
	lower := sort.Search(len(list), func(i int) bool { return list[i].time >= play.time+lo })
	upper := sort.Search(len(list), func(i int) bool { return list[i].time > play.time+hi })
	middle := lower + sort.Search(upper-lower, func(i int) bool { return list[lower+i].time >= play.time })
	right := middle
	left, leftStart, leftEnd := middle, middle, middle
	limit := len(found) + maxCandidates
	for len(found) < limit {
		if left == leftEnd && leftStart > lower {
			leftEnd = leftStart
			leftStart = lower + sort.Search(leftEnd-lower, func(i int) bool {
				return list[lower+i].time >= list[leftEnd-1].time
			})
			left = leftStart
		}
		leftAvailable := left < leftEnd
		if !leftAvailable && right == upper {
			break
		}
		var listen keyedTime
		if leftAvailable && (right == upper || play.time-list[left].time <= list[right].time-play.time) {
			listen = list[left]
			left++
		} else {
			listen = list[right]
			right++
		}
		found = append(found, pair{play.index, listen.index, abs(listen.time - play.time)})
	}
	return found
}

func pairNearest(plays []keyedTime, listens []keyedTime, lo, hi int64, candidatesLeft *int) ([]pair, error) {
	byKey := make(map[string][]keyedTime)
	for _, listen := range listens {
		byKey[listen.key] = append(byKey[listen.key], listen)
	}
	for _, list := range byKey {
		sort.SliceStable(list, func(i, j int) bool { return list[i].time < list[j].time })
	}
	var candidates []pair
	for _, play := range plays {
		previous := len(candidates)
		candidates = appendNearest(candidates, play, byKey[play.key], lo, hi)
		*candidatesLeft -= len(candidates) - previous
		if *candidatesLeft < 0 {
			return nil, ErrPlanningLimit
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].distance < candidates[j].distance })
	usedPlays, usedListens := make(map[int]bool), make(map[int]bool)
	var pairs []pair
	for _, p := range candidates {
		if !usedPlays[p.play] && !usedListens[p.listen] {
			pairs = append(pairs, p)
			usedPlays[p.play], usedListens[p.listen] = true, true
		}
	}
	return pairs, nil
}

type matchState struct {
	plays          []ExportPlay
	listens        []StoredListen
	playKeys       []string
	listenKeys     []string
	usedPlays      []bool
	usedListens    []bool
	pairs          []pair
	candidatesLeft int
}

func (m *matchState) add(p pair) {
	m.pairs = append(m.pairs, p)
	m.usedPlays[p.play], m.usedListens[p.listen] = true, true
}

func (m *matchState) matchNearest(ctx context.Context, long, late bool, lo, hi int64) error {
	if len(m.listens) == 0 {
		return nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var plays, listens []keyedTime
		for i, play := range m.plays {
			if m.usedPlays[i] || (play.MSPlayed >= MinPlayMS) != long || (late && !lateReason(play.ReasonEnd)) {
				continue
			}
			plays = append(plays, keyedTime{i, m.playKeys[i], play.ReportedMS})
			if play.StoppedMS != play.ReportedMS {
				plays = append(plays, keyedTime{i, m.playKeys[i], play.StoppedMS})
			}
		}
		if len(plays) == 0 {
			return nil
		}
		for i, listen := range m.listens {
			if !m.usedListens[i] {
				listens = append(listens, keyedTime{i, m.listenKeys[i], listen.PlayedAtMS})
			}
		}
		pairs, err := pairNearest(plays, listens, lo, hi, &m.candidatesLeft)
		if err != nil || len(pairs) == 0 {
			return err
		}
		// Matches free up further candidates for a play with more than 20
		// listens of the same recording in its window.
		for _, p := range pairs {
			m.add(p)
		}
	}
}

func lateReason(reason string) bool {
	switch reason {
	case "logout", "trackdone", "unexpected-exit", "unexpected-exit-while-paused":
		return true
	}
	return false
}

func (m *matchState) matchNextRemotePlay() {
	if len(m.listens) == 0 {
		return
	}
	order := make([]int, len(m.plays))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return m.plays[order[i]].ReportedMS < m.plays[order[j]].ReportedMS })
	var candidates []pair
	for i, listen := range m.listens {
		if m.usedListens[i] {
			continue
		}
		next := sort.Search(len(order), func(j int) bool { return m.plays[order[j]].ReportedMS > listen.PlayedAtMS })
		if next == len(order) {
			continue
		}
		p := order[next]
		play := m.plays[p]
		delay := play.ReportedMS - listen.PlayedAtMS
		if !m.usedPlays[p] && play.ReasonEnd == "remote" && delay <= lateMS && m.playKeys[p] == m.listenKeys[i] {
			candidates = append(candidates, pair{p, i, delay})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].distance < candidates[j].distance })
	for _, p := range candidates {
		if !m.usedPlays[p.play] {
			m.add(p)
		}
	}
}

func (m *matchState) moves(protected map[string]bool) []ListenMove {
	type location struct {
		listen int
		time   int64
	}
	byTrack := make(map[string][]location)
	var potential []pair
	for _, p := range m.pairs {
		listen := m.listens[p.listen]
		to := m.plays[p.play].StoppedMS
		if abs(listen.PlayedAtMS-to) > moveMinMS && !protected[listen.ID] {
			potential = append(potential, p)
			byTrack[listen.TrackID] = append(byTrack[listen.TrackID], location{p.listen, to})
		}
	}
	if len(potential) == 0 {
		return nil
	}
	for i, l := range m.listens {
		if list, relevant := byTrack[l.TrackID]; relevant {
			byTrack[l.TrackID] = append(list, location{i, l.PlayedAtMS})
		}
	}
	for _, list := range byTrack {
		sort.Slice(list, func(i, j int) bool { return list[i].time < list[j].time })
	}
	var moves []ListenMove
	const window = int64(ExtendedDuplicate / time.Millisecond)
	for _, p := range potential {
		listen := m.listens[p.listen]
		to := m.plays[p.play].StoppedMS
		list := byTrack[listen.TrackID]
		start := sort.Search(len(list), func(i int) bool { return list[i].time > to-window })
		clear := true
		for _, other := range list[start:] {
			if other.time >= to+window {
				break
			}
			if other.listen != p.listen {
				clear = false
				break
			}
		}
		if clear {
			moves = append(moves, ListenMove{listen.ID, listen.PlayedAtMS, to})
		}
	}
	return moves
}

func listenTimes(listens []StoredListen) []int64 {
	times := make([]int64, len(listens))
	for i, l := range listens {
		times[i] = l.PlayedAtMS
	}
	slices.Sort(times)
	return times
}

func nearListen(times []int64, at int64) bool {
	i := sort.Search(len(times), func(i int) bool { return times[i] >= at-lateMS })
	return i < len(times) && times[i] <= at+lateMS
}

// PlanExtended pairs an Extended export with a snapshot of stored listens.
// Pass plays in upload order. Keep the resulting plan across restarts since
// recomputing after inserts or moves could change the one-to-one pairing.
func PlanExtended(ctx context.Context, total int64, plays []ExportPlay, state PlanningState) (Plan, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	if len(plays) > MaxPlanningRows || len(state.Listens) > MaxPlanningRows {
		return Plan{}, ErrPlanningLimit
	}
	keys := make([]string, len(plays))
	recordings := make(map[string]string)
	keyFor := func(id string) string {
		if key, ok := recordings[id]; ok {
			return key
		}
		key := recordingKey(state.Tracks, id)
		recordings[id] = key
		return key
	}
	for i, play := range plays {
		keys[i] = keyFor(play.TrackID)
	}
	m := matchState{
		listens:        state.Listens,
		listenKeys:     make([]string, len(state.Listens)),
		usedListens:    make([]bool, len(state.Listens)),
		candidatesLeft: maxPlanCandidates,
	}
	repeated := repeatedPlays(plays, keys)
	for i, play := range plays {
		if !repeated[i] {
			m.plays = append(m.plays, play)
			m.playKeys = append(m.playKeys, keys[i])
		}
	}
	m.usedPlays = make([]bool, len(m.plays))
	for i, l := range m.listens {
		m.listenKeys[i] = keyFor(l.TrackID)
	}
	for _, step := range []struct {
		long, late bool
		lo, hi     int64
	}{
		{true, false, -onTimeMS, onTimeMS},
		{false, false, -onTimeMS, onTimeMS},
		{true, true, 0, lateMS},
		{false, true, 0, lateMS},
	} {
		if err := m.matchNearest(ctx, step.long, step.late, step.lo, step.hi); err != nil {
			return Plan{}, err
		}
	}
	m.matchNextRemotePlay()

	plan := Plan{TotalRows: total, Matched: len(m.pairs), Moves: m.moves(state.NewestPolled)}
	if len(m.plays) == 0 {
		return plan, ctx.Err()
	}
	first, last := m.plays[0].StoppedMS, m.plays[0].ReportedMS
	for i, play := range m.plays {
		first, last = min(first, play.StoppedMS), max(last, play.ReportedMS)
		if !m.usedPlays[i] && play.MSPlayed >= MinPlayMS {
			plan.Plays = append(plan.Plays, PlannedPlay{play.Row, play.StoppedMS, play.TrackID})
		}
	}
	var unmatched []StoredListen
	for i, l := range m.listens {
		if !m.usedListens[i] && l.PlayedAtMS >= first && l.PlayedAtMS <= last {
			unmatched = append(unmatched, l)
		}
	}
	sort.SliceStable(unmatched, func(i, j int) bool { return unmatched[i].PlayedAtMS < unmatched[j].PlayedAtMS })
	plan.UnmatchedCount = len(unmatched)
	plan.OldestUnmatched = slices.Clone(unmatched[:min(len(unmatched), maxUnmatched)])
	return plan, ctx.Err()
}
