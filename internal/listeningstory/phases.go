package listeningstory

import (
	"math"
	"slices"
	"time"

	"github.com/Kirari04/your_spotify/internal/stats"
)

const (
	hotPlays      = 6
	bridgeWeeks   = 4
	phasePlays    = 12
	shapeBefore   = 4
	shapeWeeks    = 24
	yearLaterDays = 90
	lateDays      = 60
	diveUsual     = 26
)

type DayPlays struct {
	Day   stats.Day
	Plays int64
}

type PhaseKind string

const (
	Hook     PhaseKind = "hook"
	Comeback PhaseKind = "comeback"
	Again    PhaseKind = "again"
)

type Phase struct {
	Kind      PhaseKind
	Start     stats.Day
	Weeks     int
	Plays     int64
	Ongoing   bool
	BreakDays int
	Shape     [shapeWeeks]int64
}

type ItemPhases struct {
	FirstWeek stats.Day
	Weeks     []int64
	Phases    []Phase
	KnownDays int
	YearLater *bool
}

type Listening struct {
	weekly   map[stats.Day]int64
	first    stats.Day
	average  float64
	hasPlays bool
}

// ListeningOf prepares a listener-wide baseline that can be shared across
// every artist's calculations using the same as-of day and first weekday.
func ListeningOf(days []DayPlays, today stats.Day, weekStart time.Weekday) Listening {
	weeks := make(map[stats.Day]int64)
	var first stats.Day
	var plays int64
	for i, entry := range days {
		if i == 0 || entry.Day < first {
			first = entry.Day
		}
		plays += entry.Plays
		weeks[entry.Day.WeekStart(weekStart)] += entry.Plays
	}
	return Listening{
		weekly: weeks, first: first.WeekStart(weekStart), hasPlays: len(days) > 0,
		average: float64(plays) / max(1, float64(today-first+1)/7),
	}
}

// FindPhases finds song hooks, comebacks and shorter returns. Days must be
// in ascending civil-date order and each entry must have positive plays.
func FindPhases(days []DayPlays, today stats.Day, weekStart time.Weekday) *ItemPhases {
	return new(phaseScratch).phasesOf(days, today, weekStart, nil)
}

// FindDives finds the same phase kinds using listener-relative artist
// thresholds. It takes the same sorted daily inputs as FindPhases.
func FindDives(days []DayPlays, listening Listening, today stats.Day, weekStart time.Weekday) *ItemPhases {
	return new(phaseScratch).phasesOf(days, today, weekStart, &listening)
}

type phaseScratch struct {
	weeks     []int64
	firstDays []stats.Day
}

func (scratch *phaseScratch) phasesOf(days []DayPlays, today stats.Day, weekStart time.Weekday, listening *Listening) *ItemPhases {
	if len(days) == 0 {
		return nil
	}
	first := days[0].Day.WeekStart(weekStart)
	weekOf := func(day stats.Day) int { return int(day.WeekStart(weekStart)-first) / 7 }
	n := weekOf(max(today, days[len(days)-1].Day)) + 1
	scratch.weeks = slices.Grow(scratch.weeks[:0], n)[:n]
	weeks := scratch.weeks
	clear(weeks)
	scratch.firstDays = slices.Grow(scratch.firstDays[:0], n)[:n]
	firstDays := scratch.firstDays
	for _, day := range days {
		i := weekOf(day.Day)
		if weeks[i] == 0 {
			firstDays[i] = day.Day
		}
		weeks[i] += day.Plays
	}
	out := &ItemPhases{FirstWeek: first, Weeks: weeks}
	runs, comebackWeeks := phaseRuns(weeks, first, listening)
	for i, run := range runs {
		phase := Phase{Kind: Hook, Start: firstDays[run.from], Weeks: run.to - run.from + 1,
			Plays: run.plays, Ongoing: len(weeks)-1-run.to <= bridgeWeeks}
		if i > 0 {
			gap := run.from - runs[i-1].to - 1
			phase.Kind = Again
			if gap >= comebackWeeks {
				phase.Kind = Comeback
			}
			phase.BreakDays = 7 * gap
		}
		for w := range phase.Shape {
			phase.Shape[w] = playsAt(weeks, run.from-shapeBefore+w)
		}
		out.Phases = append(out.Phases, phase)
	}
	if len(out.Phases) > 0 {
		hook := out.Phases[0]
		out.KnownDays = int(hook.Start - days[0].Day)
		from := hook.Start + 365
		if to := from + yearLaterDays; today >= to-1 {
			played := slices.ContainsFunc(days, func(d DayPlays) bool {
				return d.Day >= from && d.Day < to
			})
			out.YearLater = &played
		}
	}
	return out
}

type phaseRun struct {
	from, to int
	plays    int64
}

func phaseRuns(weeks []int64, first stats.Day, listening *Listening) ([]phaseRun, int) {
	hot, minimum, comeback := int64(hotPlays), int64(phasePlays), 12
	warm := 0
	if listening != nil {
		comeback = 26
		if !listening.hasPlays {
			return nil, comeback
		}
		hot = max(hot, int64(math.Round(0.06*listening.average)))
		minimum = max(minimum, int64(math.Round(0.165*listening.average)))
		warm = int(listening.first-first)/7 + diveUsual
	}

	var runs []phaseRun
	var usual int64
	for i, plays := range weeks {
		// Usual listening excludes the immediate neighbour on either side
		// of this week. Quiet weeks in the 26-week baseline count as zero.
		usual += playsAt(weeks, i-2) - playsAt(weeks, i-2-diveUsual)
		if i < warm || plays == 0 {
			continue
		}
		nearby := playsAt(weeks, i-1) + plays + playsAt(weeks, i+1)
		if nearby < hot {
			continue
		}
		if listening != nil {
			day := first + stats.Day(i*7)
			total := listening.weekly[day]
			// The legacy baseline is clipped to the item's week series.
			if i > 0 {
				total += listening.weekly[day-7]
			}
			if i+1 < len(weeks) {
				total += listening.weekly[day+7]
			}
			if float64(nearby) < 0.04*float64(total) || float64(nearby) < 6*(float64(usual)/diveUsual) {
				continue
			}
		}
		if n := len(runs); n > 0 && i-runs[n-1].to-1 <= bridgeWeeks {
			runs[n-1].to = i
		} else {
			runs = append(runs, phaseRun{from: i, to: i})
		}
	}
	for i, run := range runs {
		for _, plays := range weeks[run.from : run.to+1] {
			runs[i].plays += plays
		}
	}
	return slices.DeleteFunc(runs, func(run phaseRun) bool { return run.plays < minimum }), comeback
}

func playsAt(weeks []int64, i int) int64 {
	if i < 0 || i >= len(weeks) {
		return 0
	}
	return weeks[i]
}
