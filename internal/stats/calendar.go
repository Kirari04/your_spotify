package stats

import "time"

const secondsPerDay = 24 * 60 * 60

// Day is a civil date expressed as the number of calendar days since 1970-01-01.
// Consecutive dates differ by one even when the timezone changes offset.
type Day int64

// LocalDay labels an instant with its calendar date in loc, which must be non-nil.
func LocalDay(at time.Time, loc *time.Location) Day {
	return DateDay(at.In(loc).Date())
}

// DateDay constructs a civil date from valid Gregorian date fields.
func DateDay(year int, month time.Month, day int) Day {
	return Day(time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Unix() / secondsPerDay)
}

func (d Day) utcDate() time.Time {
	return time.Unix(int64(d)*secondsPerDay, 0).UTC()
}

// Date returns the Gregorian year, month, and day of d.
func (d Day) Date() (year int, month time.Month, day int) {
	return d.utcDate().Date()
}

func (d Day) String() string {
	return d.utcDate().Format(time.DateOnly)
}

// WeekStart gives the civil date of the first day of this week.
func (d Day) WeekStart(weekStartsOn time.Weekday) Day {
	offset := (d.utcDate().Weekday() - weekStartsOn + 7) % 7
	return d - Day(offset)
}

// PeriodDays returns the first and last civil dates in a nonempty interval
// with an exclusive end. The dates can label recap and story intervals.
func PeriodDays(start, end time.Time, loc *time.Location) (first, last Day) {
	return LocalDay(start, loc), LocalDay(end.Add(-time.Nanosecond), loc)
}
