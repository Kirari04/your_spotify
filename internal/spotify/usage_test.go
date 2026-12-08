package spotify

import (
	"testing"
	"time"
)

func TestCalculateBudgetRollingHourBuckets(t *testing.T) {
	hour := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	limits := BudgetLimits{Daily: 4500, Hourly: 100}
	tests := []struct {
		name      string
		now       time.Time
		recent    []RecentBucket
		used      int
		exhausted BudgetWindow
		until     time.Time
	}{
		{name: "room", now: hour.Add(15 * time.Minute), recent: []RecentBucket{
			{Start: hour.Add(-45 * time.Minute), Total: 40}, {Start: hour.Add(10 * time.Minute), Total: 40},
		}, used: 80},
		// The bucket that contains now minus one hour counts in full.
		{name: "cutoff bucket counts", now: hour.Add(14*time.Minute + 59*time.Second), recent: []RecentBucket{
			{Start: hour.Add(-50 * time.Minute), Total: 60}, {Start: hour.Add(-time.Hour), Total: 60},
		}, used: 60},
		{name: "cutoff bucket inclusive", now: hour.Add(10*time.Minute + 59*time.Second), recent: []RecentBucket{
			{Start: hour.Add(-50 * time.Minute), Total: 60}, {Start: hour.Add(10 * time.Minute), Total: 40},
		}, used: 100, exhausted: BudgetHourly, until: hour.Add(15 * time.Minute)},
		// Oldest buckets leave until 90 attempts remain.
		{name: "several buckets expire", now: hour.Add(30 * time.Minute), recent: []RecentBucket{
			{Start: hour.Add(-25 * time.Minute), Total: 5},
			{Start: hour.Add(-20 * time.Minute), Total: 10},
			{Start: hour.Add(25 * time.Minute), Total: 90},
		}, used: 105, exhausted: BudgetHourly, until: hour.Add(45 * time.Minute)},
		// Attempts recorded with a later clock count until they expire.
		{name: "later clock", now: hour, recent: []RecentBucket{{Start: hour.Add(time.Hour), Total: 100}},
			used: 100, exhausted: BudgetHourly, until: hour.Add(2*time.Hour + 5*time.Minute)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			records := BudgetRecords{Limits: limits, Recent: test.recent}
			usage := CalculateBudget(records, test.now)
			if usage.HourlyUsed != test.used || usage.Exhausted != test.exhausted || !usage.Until.Equal(test.until) {
				t.Fatalf("usage = %+v", usage)
			}
			if test.exhausted == "" {
				return
			}
			// Assuming no further attempts, the job has resume room at Until and not before.
			if later := CalculateBudget(records, usage.Until); later.Exhausted != "" || !later.HasRoom() {
				t.Fatalf("at resume time: %+v", later)
			}
			if before := CalculateBudget(records, usage.Until.Add(-time.Millisecond)); before.HasRoom() {
				t.Fatalf("room before resume time: %+v", before)
			}
		})
	}
}

// Attempts clustered at the end of an hour must stay counted for a full hour.
// Prorating the previous hour's total would admit about 250 more attempts in
// a real trailing hour with this 300 limit.
func TestCalculateBudgetLateHourClusterStaysCounted(t *testing.T) {
	hour := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	limits := BudgetLimits{Daily: 4500, Hourly: 300}
	sent := make([]time.Time, 0, 1000)
	for i := range 300 {
		sent = append(sent, hour.Add(-10*time.Minute+time.Duration(i)*2*time.Second))
	}
	records := func(now time.Time) BudgetRecords {
		r := BudgetRecords{Limits: limits}
		for _, at := range sent {
			if bucket := at.Truncate(RecentBucketSize); !bucket.Before(RecentCutoff(now)) {
				r.Recent = append(r.Recent, RecentBucket{Start: bucket, Total: 1})
			}
		}
		return r
	}

	at := hour.Add(10 * time.Minute)
	usage := CalculateBudget(records(at), at)
	// The first five minutes of the cluster leave the window up to five minutes late.
	want := hour.Add(55 * time.Minute)
	if usage.HourlyUsed != 300 || usage.Exhausted != BudgetHourly || !usage.Until.Equal(want) {
		t.Fatalf("after the cluster = %+v", usage)
	}

	// A background worker sends whenever admission allows it for two hours.
	for at := hour; at.Before(hour.Add(2 * time.Hour)); at = at.Add(time.Second) {
		if CalculateBudget(records(at), at).Exhausted == "" {
			sent = append(sent, at)
		}
		trailing := 0
		for _, s := range sent {
			if s.After(at.Add(-time.Hour)) {
				trailing++
			}
		}
		if trailing > limits.Hourly {
			t.Fatalf("%d attempts in the hour before %v", trailing, at)
		}
	}
	if first := sent[300]; first.Before(want) {
		t.Fatalf("background work resumed at %v, before %v", first, want)
	}
}

func TestCalculateBudgetDefaultsAndLaterWindow(t *testing.T) {
	hour := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	now := hour.Add(30 * time.Minute)
	usage := CalculateBudget(BudgetRecords{}, now)
	if usage.Budget != DefaultDailyBudget || usage.HourlyBudget != DefaultHourlyBudget || usage.Exhausted != "" || !usage.HasRoom() {
		t.Fatalf("defaults = %+v", usage)
	}

	// Both windows are exhausted. Until is the longer wait and Exhausted names its window.
	for _, test := range []struct {
		oldest    time.Duration
		exhausted BudgetWindow
		until     time.Time
	}{
		{oldest: -24 * time.Hour, exhausted: BudgetHourly, until: hour.Add(time.Hour + 5*time.Minute)},
		{oldest: -time.Hour, exhausted: BudgetDaily, until: hour.Add(24 * time.Hour)},
	} {
		usage = CalculateBudget(BudgetRecords{
			Limits: BudgetLimits{Daily: 500, Hourly: 100},
			Hours: []UsageHour{
				{Hour: hour.Add(test.oldest), Total: 400, Background: 400},
				{Hour: hour, Total: 200, Background: 150},
			},
			Recent: []RecentBucket{{Start: hour, Total: 200}},
		}, now)
		if usage.Exhausted != test.exhausted || usage.Used != 600 || usage.Background != 550 ||
			usage.HourlyUsed != 200 || !usage.Until.Equal(test.until) {
			t.Fatalf("both windows with oldest hour %v = %+v", test.oldest, usage)
		}
	}
}
