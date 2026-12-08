package stats

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"
)

type parityArtistStep struct {
	Day     string
	Artists map[string]int64
}

func (step parityArtistStep) toStep(t *testing.T) ArtistStep {
	out := ArtistStep{Day: parseDay(t, step.Day), Artists: make(map[string]Counts)}
	for id, plays := range step.Artists {
		out.Plays += plays
		out.Artists[id] = Counts{Plays: plays}
	}
	return out
}

type parityArtistRank struct {
	ID    string
	Plays int64
}

func TestLegacyParity(t *testing.T) {
	var fixture struct {
		Sessions []struct {
			Name         string
			PlaysMinutes [][2]int64
			GapMinutes   time.Duration
			Limit        int
			Expected     [][3]int64
		}
		LocalDays []struct {
			Zone string
			At   time.Time
			Day  string
		}
		PeriodDays []struct {
			Zone       string
			Start, End time.Time
			Expected   [2]string
		}
		Streaks []struct {
			Name    string
			Days    []string
			AsOf    string
			Current int
			Longest *struct {
				Start, End string
				Days       int
			}
		}
		Weeks []struct {
			Name         string
			WeekStartsOn time.Weekday
			Days         []parityArtistStep
			Expected     []parityArtistStep
		}
		ArtistRanks []struct {
			Name           string
			Steps          []parityArtistStep
			Limit          int
			ExpectedSteps  [][]parityArtistRank
			ExpectedPeriod []parityArtistRank
		}
		Taste []struct {
			Name       string
			Years      []ReleaseYear
			AsOfYear   int
			Median     *int
			MusicalAge *int
		}
	}
	data, err := os.ReadFile("testdata/legacy-parity.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}

	for _, test := range fixture.Sessions {
		t.Run("sessions/"+test.Name, func(t *testing.T) {
			var listens []Listen
			for _, row := range test.PlaysMinutes {
				listens = append(listens, Listen{PlayedAt: time.Unix(row[0]*60, 0), DurationMS: row[1] * 60_000})
			}
			gap := test.GapMinutes * time.Minute
			sessions := LongestSessions(listens, gap, test.Limit)
			assertEqual(t, LongestSessionsSeq(slices.Values(listens), gap, test.Limit), sessions)
			var got [][3]int64
			for _, session := range sessions {
				got = append(got, [3]int64{session.Listens[0].PlayedAt.Unix() / 60, session.ElapsedMS / 60_000, int64(len(session.Listens))})
			}
			if !slices.Equal(got, test.Expected) {
				t.Errorf("sessions = %v, want %v", got, test.Expected)
			}
		})
	}
	for _, test := range fixture.LocalDays {
		t.Run("local-day/"+test.Zone+"/"+test.Day, func(t *testing.T) {
			assertEqual(t, LocalDay(test.At, zone(t, test.Zone)).String(), test.Day)
		})
	}
	for _, test := range fixture.PeriodDays {
		t.Run("period-days/"+test.Expected[0], func(t *testing.T) {
			first, last := PeriodDays(test.Start, test.End, zone(t, test.Zone))
			assertEqual(t, [2]string{first.String(), last.String()}, test.Expected)
		})
	}
	for _, test := range fixture.Streaks {
		t.Run("streaks/"+test.Name, func(t *testing.T) {
			var days []Day
			for _, day := range test.Days {
				days = append(days, parseDay(t, day))
			}
			want := Streaks{Current: test.Current}
			if test.Longest != nil {
				want.Longest = &Streak{
					Start: parseDay(t, test.Longest.Start),
					End:   parseDay(t, test.Longest.End),
					Days:  test.Longest.Days,
				}
			}
			got := ComputeStreaks(days, parseDay(t, test.AsOf))
			assertEqual(t, got.Current, want.Current)
			if want.Longest == nil || got.Longest == nil {
				assertEqual(t, got.Longest, want.Longest)
			} else {
				assertEqual(t, *got.Longest, *want.Longest)
			}
		})
	}
	for _, test := range fixture.Weeks {
		t.Run("weeks/"+test.Name, func(t *testing.T) {
			days := make([]ArtistStep, 0, len(test.Days))
			for _, day := range test.Days {
				days = append(days, day.toStep(t))
			}
			want := make([]ArtistStep, 0, len(test.Expected))
			for _, day := range test.Expected {
				want = append(want, day.toStep(t))
			}
			assertEqual(t, MergeDaysIntoWeeks(days, test.WeekStartsOn), want)
		})
	}
	for _, test := range fixture.ArtistRanks {
		t.Run("artist-ranks/"+test.Name, func(t *testing.T) {
			var steps []ArtistStep
			for i, entry := range test.Steps {
				step := entry.toStep(t)
				steps = append(steps, step)
				checkArtistRanks(t, step.TopArtists(test.Limit), test.ExpectedSteps[i])
			}
			checkArtistRanks(t, TopArtistsOfPeriod(steps, test.Limit), test.ExpectedPeriod)
		})
	}
	for _, test := range fixture.Taste {
		t.Run("taste/"+test.Name, func(t *testing.T) {
			median, ok := MedianReleaseYear(test.Years)
			assertEqual(t, ok, test.Median != nil)
			if test.Median != nil {
				assertEqual(t, median, *test.Median)
				assertEqual(t, MusicalAge(median, test.AsOfYear), *test.MusicalAge)
			}
		})
	}
}

func checkArtistRanks(t *testing.T, ranks []ArtistRank, want []parityArtistRank) {
	t.Helper()
	got := make([]parityArtistRank, 0, len(ranks))
	for _, rank := range ranks {
		got = append(got, parityArtistRank{ID: rank.ArtistID, Plays: rank.Plays})
	}
	assertEqual(t, got, want)
}

func assertEqual[T any](t *testing.T, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func parseDay(t *testing.T, date string) Day {
	t.Helper()
	at, err := time.Parse(time.DateOnly, date)
	if err != nil {
		t.Fatal(err)
	}
	return DateDay(at.Date())
}

func instant(t *testing.T, timestamp string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func zone(t testing.TB, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
