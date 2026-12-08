package listeningstory

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/stats"
)

//go:embed testdata/legacy-parity.json
var legacyFixture []byte

// The Vitest checker in testdata runs these same cases through the original
// TypeScript algorithms, including their edge and threshold decisions.
func TestLegacyParity(t *testing.T) {
	var fixture struct {
		Eras []struct {
			Name     string
			Months   [][3]int64
			MinShare float64
			Expected json.RawMessage
		}
		Phases []struct {
			Name       string
			Days       [][2]int64
			Today      int64
			WeekStart  time.Weekday
			AllWeekly  int64
			AllStart   int64
			FirstWeek  int64
			KnownDays  int
			YearLater  *bool
			Expected   json.RawMessage
			FirstShape []int64
		}
	}
	requireOK(t, json.Unmarshal(legacyFixture, &fixture))
	for _, row := range fixture.Eras {
		t.Run("eras/"+row.Name, func(t *testing.T) {
			var months []EraMonth
			for i, month := range row.Months {
				counts := make(map[string]int64)
				for j, id := range []string{"a", "b"} {
					if plays := month[j+1]; plays > 0 {
						counts[id] = plays
					}
				}
				months = append(months, EraMonth{DateMonth(2024, time.Month(i+1)), month[0], counts})
			}
			actual := make([][]any, 0)
			for _, e := range FindEras(months, row.MinShare) {
				actual = append(actual, []any{e.Key, e.From.String(), e.To.String(), e.Plays, e.Total})
			}
			checkJSON(t, actual, row.Expected)
		})
	}
	epoch := stats.DateDay(2024, time.January, 1)
	for _, row := range fixture.Phases {
		t.Run("phases/"+row.Name, func(t *testing.T) {
			var days []DayPlays
			for _, d := range row.Days {
				days = append(days, DayPlays{epoch + stats.Day(d[0]), d[1]})
			}
			today := epoch + stats.Day(row.Today)
			var result *ItemPhases
			if row.AllWeekly > 0 {
				var all []DayPlays
				for at := row.AllStart; at <= row.Today; at += 7 {
					all = append(all, DayPlays{epoch + stats.Day(at), row.AllWeekly})
				}
				result = FindDives(days, ListeningOf(all, today, row.WeekStart), today, row.WeekStart)
			} else {
				result = FindPhases(days, today, row.WeekStart)
			}
			if result.FirstWeek != epoch+stats.Day(row.FirstWeek) || result.KnownDays != row.KnownDays ||
				!reflect.DeepEqual(result.YearLater, row.YearLater) {
				t.Fatalf("phase metadata = %+v, want first week %s, known days %d, year later %v",
					result, epoch+stats.Day(row.FirstWeek), row.KnownDays, row.YearLater)
			}
			actual := make([][]any, 0)
			for _, phase := range result.Phases {
				actual = append(actual, []any{phase.Kind, phase.Start - epoch, phase.Weeks, phase.Plays, phase.Ongoing, phase.BreakDays})
			}
			checkJSON(t, actual, row.Expected)
			if row.FirstShape != nil && !reflect.DeepEqual(result.Phases[0].Shape[:], row.FirstShape) {
				t.Fatalf("first phase shape = %v, want %v", result.Phases[0].Shape, row.FirstShape)
			}
		})
	}
}

func checkJSON(t *testing.T, actual any, expected json.RawMessage) {
	t.Helper()
	data := value[[]byte](t)(json.Marshal(actual))
	var want bytes.Buffer
	requireOK(t, json.Compact(&want, expected))
	if !bytes.Equal(data, want.Bytes()) {
		t.Errorf("result = %s, want %s", data, want.Bytes())
	}
}

func value[T any](t *testing.T) func(T, error) T {
	t.Helper()
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
