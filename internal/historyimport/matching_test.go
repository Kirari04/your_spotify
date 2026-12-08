package historyimport

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"testing"
	"time"
)

func at(s string) int64 {
	parsed, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return parsed.UnixMilli()
}

func TestOfflineStoppedAt(t *testing.T) {
	const start = 1654345312029
	const duration = 180220
	for _, test := range []struct {
		name      string
		ts        int64
		start     float64
		corrected bool
	}{
		{"older millisecond timestamp", at("2022-06-06T17:03:58Z"), start, true},
		{"paused less than a minute", at("2022-06-04T12:25:40Z"), start, false},
		{"exact minute", start + duration + 60_000, start, false},
		{"exactly thirty days", start + duration + 30*24*3600_000, start, true},
		{"over thirty days", start + duration + 30*24*3600_000 + 1, start, false},
		{"second resolution", at("2024-03-01T12:00:00Z"), 1709290000, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			want := test.ts
			if test.corrected {
				want = start + duration
			}
			if got := offlineStoppedAt(test.ts, test.start, duration); got != want {
				t.Fatalf("stop time = %d, want %d", got, want)
			}
		})
	}
}

func makePlay(row int64, id string, offset int64, ms float64, reason string) ExportPlay {
	return ExportPlay{Row: row, TrackID: id, ReportedMS: offset, StoppedMS: offset, MSPlayed: ms, ReasonEnd: reason}
}

func TestExtendedMatching(t *testing.T) {
	const hour = 3600_000
	offline := makePlay(1, "off", 20*hour, 180_000, "trackdone")
	offline.StoppedMS = hour
	for _, test := range []struct {
		name   string
		plays  []ExportPlay
		state  PlanningState
		rows   []int64
		moves  []ListenMove
		paired int
	}{
		{
			name: "prioritizes long on time plays, then matches short plays too",
			plays: []ExportPlay{
				makePlay(0, "a", 0, 1000, "trackerror"),
				makePlay(1, "a", 180_000, MinPlayMS, "trackdone"),
			},
			state:  PlanningState{Listens: []StoredListen{{"second", "a", 180_500}, {"first", "a", 500}}},
			paired: 2,
		},
		{
			name: "follows a merge chain and matches normalized ISRC",
			plays: []ExportPlay{
				makePlay(0, "dup", 0, 90_000, "trackdone"),
				makePlay(1, "other-release", hour, 90_000, "trackdone"),
				makePlay(2, "different-recording", 2*hour, 90_000, "trackdone"),
			},
			state: PlanningState{
				Listens: []StoredListen{{"x", "canonical", 1000}, {"y", "canonical", hour + 2000}, {"z", "canonical", 2*hour + 2000}},
				Tracks: map[string]StoredTrack{
					"dup": {MergedInto: "mid"}, "mid": {MergedInto: "canonical"},
					"canonical": {ISRC: "ZZABC1234567"}, "other-release": {ISRC: "zz-abc-12-34567"},
					"different-recording": {ISRC: "ZZABC1234568"},
				},
			},
			rows: []int64{2}, paired: 2,
		},
		{
			name: "matches late finishes before short plays and respects protected timestamps",
			plays: []ExportPlay{
				makePlay(0, "a", 0, 100_000, "trackdone"),
				makePlay(1, "a", 6*hour, 1000, "logout"),
				makePlay(2, "b", 0, 100_000, "logout"),
				makePlay(3, "c", 0, 100_000, "fwdbtn"),
			},
			state: PlanningState{
				Listens:      []StoredListen{{"x", "a", 7 * hour}, {"y", "b", 7 * hour}, {"z", "c", 7 * hour}},
				NewestPolled: map[string]bool{"y": true},
			},
			rows: []int64{3}, moves: []ListenMove{{"x", 7 * hour, 0}}, paired: 2,
		},
		{
			name: "claims an early listen only for the next remote play",
			plays: []ExportPlay{
				makePlay(0, "b", 4*hour, 100_000, "remote"),
				makePlay(1, "a", 2*hour, 100_000, "remote"),
			},
			state: PlanningState{Listens: []StoredListen{{"x", "a", hour}, {"y", "b", hour}}},
			rows:  []int64{0}, moves: []ListenMove{{"x", hour, 2 * hour}}, paired: 1,
		},
		{
			name: "matches offline plays at sync time or corrected stop time",
			plays: []ExportPlay{
				makePlay(0, "off", 21*hour, 90_000, "trackdone"),
				offline,
			},
			state: PlanningState{Listens: []StoredListen{{"sync", "off", 20 * hour}, {"stop", "off", 21 * hour}}},
			moves: []ListenMove{{"sync", 20 * hour, hour}}, paired: 2,
		},
		{
			name: "keeps the longest duplicate and retains a play exactly thirty seconds later",
			plays: []ExportPlay{
				makePlay(0, "a", hour, 80_000, "unexpected-exit"),
				makePlay(1, "a", hour+1000, 90_000, "trackdone"),
				makePlay(2, "a", hour+31_000, MinPlayMS, "trackdone"),
				makePlay(3, "b", hour, 90_000, "trackdone"),
			},
			rows: []int64{1, 2, 3},
		},
		{
			name: "move respects a same-track listen's original position",
			plays: []ExportPlay{
				makePlay(0, "a", hour, 100_000, "logout"),
				makePlay(1, "a", hour+30_000, 30_000, "logout"),
			},
			state:  PlanningState{Listens: []StoredListen{{"x", "a", hour + 1000}, {"y", "a", 5 * hour}}},
			paired: 2,
		},
		{
			name: "one listen cannot absorb two plays",
			plays: []ExportPlay{
				makePlay(0, "a", 0, 100_000, "trackdone"),
				makePlay(1, "a", 240_000, 100_000, "trackdone"),
			},
			state: PlanningState{Listens: []StoredListen{{"x", "a", 1200}}},
			rows:  []int64{1}, paired: 1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			plan, err := PlanExtended(t.Context(), int64(len(test.plays)), test.plays, test.state)
			if err != nil {
				t.Fatal(err)
			}
			rows := make([]int64, len(plan.Plays))
			for i, play := range plan.Plays {
				rows[i] = play.Row
			}
			if !slices.Equal(rows, test.rows) || !slices.Equal(plan.Moves, test.moves) || plan.Matched != test.paired {
				t.Fatalf("plan = %+v, want rows %v, moves %v and %d matches", plan, test.rows, test.moves, test.paired)
			}
		})
	}
}

func TestDenseExtendedHistoryDoesNotLoseMatches(t *testing.T) {
	const count = 80
	var plays []ExportPlay
	var listens []StoredListen
	for i := range count {
		end := int64(i) * 90_000
		plays = append(plays, makePlay(int64(i), "loop", end, 100_000, "trackdone"))
		listens = append(listens, StoredListen{fmt.Sprint(i), "loop", end + 6*3600_000})
	}
	plan, err := PlanExtended(t.Context(), count, plays, PlanningState{Listens: listens})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Matched != count || len(plan.Plays) != 0 {
		t.Fatalf("matched %d and planned %d of %d repeated listens", plan.Matched, len(plan.Plays), count)
	}
}

func TestExtendedMatchingStopsWhenCandidateBudgetIsExhausted(t *testing.T) {
	plays := []keyedTime{{index: 0, key: "track", time: 100}}
	listens := []keyedTime{{index: 0, key: "track", time: 110}}
	remaining := 1
	if _, err := pairNearest(plays, listens, -20, 20, &remaining); err != nil {
		t.Fatal(err)
	}
	if _, err := pairNearest(plays, listens, -20, 20, &remaining); err != ErrPlanningLimit {
		t.Fatalf("matching with exhausted budget = %v", err)
	}
}

func TestNearestMatchesStableReference(t *testing.T) {
	var list []keyedTime
	for i := range 200 {
		list = append(list, keyedTime{i, "a", int64(i / 3)})
	}
	for i := int64(0); i <= 70; i++ {
		for _, offsets := range [][2]int64{{-100, 100}, {-2, 0}, {-6, 12}, {0, 100}, {3, 10}, {-10, -5}} {
			play := keyedTime{0, "a", i}
			var want []pair
			for _, listen := range list {
				if d := listen.time - play.time; d >= offsets[0] && d <= offsets[1] {
					want = append(want, pair{play.index, listen.index, abs(d)})
				}
			}
			sort.SliceStable(want, func(i, j int) bool { return want[i].distance < want[j].distance })
			want = want[:min(len(want), maxCandidates)]
			if got := appendNearest(nil, play, list, offsets[0], offsets[1]); !reflect.DeepEqual(got, want) {
				t.Fatalf("nearest(%d, %d, %d) = %v, want %v", i, offsets[0], offsets[1], got, want)
			}
		}
	}
}
