package spotify

import (
	"testing"
	"time"
)

// budgetSim records attempts the way spotifydb does: per UTC hour and per
// RecentBucketSize bucket.
type budgetSim struct {
	limits BudgetLimits
	hours  map[time.Time]*UsageHour
	recent map[time.Time]int
}

func (s *budgetSim) record(at time.Time, background bool) {
	hour := at.Truncate(time.Hour)
	if s.hours[hour] == nil {
		s.hours[hour] = &UsageHour{Hour: hour}
	}
	s.hours[hour].Total++
	if background {
		s.hours[hour].Background++
	}
	s.recent[at.Truncate(RecentBucketSize)]++
}

func (s *budgetSim) usage(now time.Time) BudgetUsage {
	records := BudgetRecords{Limits: s.limits}
	for start, hour := range s.hours {
		if start.Before(now.Truncate(time.Hour).Add(-24 * time.Hour)) {
			delete(s.hours, start)
			continue
		}
		records.Hours = append(records.Hours, *hour)
	}
	for start, total := range s.recent {
		if start.Before(RecentCutoff(now)) {
			delete(s.recent, start)
			continue
		}
		records.Recent = append(records.Recent, RecentBucket{Start: start, Total: total})
	}
	return CalculateBudget(records, now)
}

// simulateImport runs a history import for hours beside one browser tab that
// reads the player every playerInterval, the listening collector polling an
// active listener every two minutes, and an hourly token refresh, after a day
// of the same foreground traffic. The import sends as fast as the queue
// allows while the limits allow it. When paused, it waits for the retry time
// or resumes earlier when CanResume allows it, as the import and ISRC
// workers do. It returns the background attempts per hour and the longest
// wait between them.
func simulateImport(limits BudgetLimits, playerInterval time.Duration, hours int) ([]int, time.Duration) {
	start := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	sim := &budgetSim{limits: limits, hours: map[time.Time]*UsageHour{}, recent: map[time.Time]int{}}
	foreground := func(at time.Time) int {
		n := 0
		elapsed := at.Sub(start)
		for _, every := range []time.Duration{playerInterval, 2 * time.Minute, time.Hour} {
			if elapsed%every == 0 {
				n++
			}
		}
		return n
	}
	for at := start.Add(-24 * time.Hour); at.Before(start); at = at.Add(time.Second) {
		for range foreground(at) {
			sim.record(at, false)
		}
	}

	var (
		paused   bool
		deadline time.Time
		window   BudgetWindow
		sent     = make([]int, hours)
		lastSent time.Time
		longest  time.Duration
	)
	for at := start; at.Before(start.Add(time.Duration(hours) * time.Hour)); at = at.Add(time.Second) {
		for range foreground(at) {
			sim.record(at, false)
		}
		usage := sim.usage(at)
		if paused && (!at.Before(deadline) || usage.CanResume(window)) {
			paused = false
		}
		if paused || at.Before(lastSent.Add(DefaultMinDelay)) {
			continue
		}
		if usage.Exhausted != "" {
			paused, deadline, window = true, usage.Until, usage.Exhausted
			continue
		}
		sim.record(at, true)
		sent[int(at.Sub(start)/time.Hour)]++
		if !lastSent.IsZero() {
			longest = max(longest, at.Sub(lastSent))
		}
		lastSent = at
	}
	if !lastSent.IsZero() {
		longest = max(longest, start.Add(time.Duration(hours)*time.Hour).Sub(lastSent))
	}
	return sent, longest
}

// A tab that plays music all day reads the player once a minute and after
// each track, about 70 times an hour for 3.5-minute tracks; 80 are simulated.
// Beside it and routine collection, the default limits leave an import
// about 1,800 requests a day.
func TestDefaultBudgetLeavesRoomForImportsBesidePlayback(t *testing.T) {
	const days = 2
	sent, longest := simulateImport(BudgetLimits{}, 45*time.Second, days*24)
	for day := range days {
		total := 0
		for _, n := range sent[day*24 : (day+1)*24] {
			total += n
		}
		t.Logf("day %d: %d background requests", day+1, total)
		if total < 1500 {
			t.Errorf("day %d: only %d background requests", day+1, total)
		}
	}
	if sent[0] < 100 {
		t.Errorf("only %d background requests in the first hour", sent[0])
	}
	// After an import uses the day's share, it waits for the oldest hours of
	// the daily window to leave it.
	t.Logf("longest wait between background requests: %v", longest)
	if longest > 15*time.Hour {
		t.Errorf("background work waited %v", longest)
	}

	// Reading every ten seconds alone used more than the hourly limit.
	if sent, _ := simulateImport(BudgetLimits{}, 10*time.Second, 2); sent[0]+sent[1] != 0 {
		t.Errorf("%d background requests beside a player read every ten seconds", sent[0]+sent[1])
	}
}
