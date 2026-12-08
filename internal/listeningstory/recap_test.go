package listeningstory

import (
	"fmt"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/stats"
)

func TestRecapWindowClipsToLocalCalendar(t *testing.T) {
	ny := value[*time.Location](t)(time.LoadLocation("America/New_York"))
	for _, test := range []struct {
		name, now, previousEnd string
	}{
		{"skipped hour advances by the gap", "2025-03-10T02:30:00-04:00", "2024-03-10T03:30:00-04:00"},
		{"repeated hour chooses the first occurrence", "2025-11-03T01:30:00-05:00", "2024-11-03T01:30:00-04:00"},
	} {
		t.Run(test.name, func(t *testing.T) {
			now := utc(t, test.now).In(ny)
			window := value[AnnualWindow](t)(RecapWindow(now.Year(), now))
			if got := window.Previous.End.Format(time.RFC3339); got != test.previousEnd {
				t.Fatalf("previous end = %s, want %s", got, test.previousEnd)
			}
		})
	}
	window := value[AnnualWindow](t)(RecapWindow(2024, utc(t, "2025-12-01T10:00:00Z").In(ny)))
	if window.SoFar || window.Current.End.Format(time.RFC3339) != "2025-01-01T00:00:00-05:00" ||
		window.Previous.End.Format(time.RFC3339) != "2024-01-01T00:00:00-05:00" {
		t.Fatalf("completed recap = %+v", window)
	}
}

func TestRankChangesLimitsPreviousRanksAndDroppedItems(t *testing.T) {
	var previous []RecapItem
	for i := 1; i <= 501; i++ {
		previous = append(previous, RecapItem{ID: fmt.Sprint(i)})
	}
	current := []RecapItem{{ID: "2"}, {ID: "new"}, {ID: "500"}, {ID: "501"}}
	out := rankChanges(current, previous)
	checkJSON(t, out.Current, []byte(`[
		{"Item":{"ID":"2","Plays":0,"DurationMS":0},"Rank":1,"Before":2},
		{"Item":{"ID":"new","Plays":0,"DurationMS":0},"Rank":2,"Before":0},
		{"Item":{"ID":"500","Plays":0,"DurationMS":0},"Rank":3,"Before":500},
		{"Item":{"ID":"501","Plays":0,"DurationMS":0},"Rank":4,"Before":0}
	]`))
	if len(out.Dropped) != 19 || out.Dropped[0].Before != 1 || out.Dropped[1].Before != 3 ||
		out.Dropped[18].Before != 20 {
		t.Fatalf("dropped = %+v", out.Dropped)
	}
}

func TestPercentChangeLegacyRounding(t *testing.T) {
	for _, test := range []struct {
		previous, current int64
		want              int
	}{
		{3, 5, 66}, {3, 2, -33}, {50, 57, 14}, {100, 120, 20},
		{0, 5, 100}, {5, 0, -100}, {0, 0, 0},
	} {
		if got := PercentChange(test.previous, test.current); got != test.want {
			t.Errorf("PercentChange(%d, %d) = %d, want %d", test.previous, test.current, got, test.want)
		}
	}
}

func TestListeningRhythmUsesRoundedSharesAndNotableChanges(t *testing.T) {
	overview := func(morning, evening, night int64) stats.ListeningOverview {
		return stats.ListeningOverview{
			Counts: stats.Counts{Plays: 3, DurationMS: morning + evening + night},
			Heatmap: []stats.HeatmapCell{
				{Hour: 5, Counts: stats.Counts{DurationMS: morning}},
				{Hour: 17, Counts: stats.Counts{DurationMS: evening}},
				{Hour: 4, Counts: stats.Counts{DurationMS: night}},
			},
		}
	}
	for _, test := range []struct {
		current, previous stats.ListeningOverview
		want              ListeningRhythm
	}{
		{overview(40, 35, 25), stats.ListeningOverview{}, ListeningRhythm{Part: Evening, Share: 35}},
		{overview(40, 35, 25), overview(41, 32, 27), ListeningRhythm{Part: Evening, Share: 35, PreviousShare: 32, Compared: true}},
		{overview(40, 35, 25), overview(41, 33, 26), ListeningRhythm{Compared: true}},
	} {
		if got := listeningRhythm(test.current, test.previous); got != test.want {
			t.Errorf("rhythm = %+v, want %+v", got, test.want)
		}
	}
}
