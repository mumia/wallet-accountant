package domain

import (
	"iter"
	"time"
)

// RecurrenceKind is how often a Scheduled transaction's term repeats.
type RecurrenceKind string

// The recurrence kinds (scheduled-transactions spec Q16). There's no
// shifting to business days.
const (
	// Once is a single Occurrence, on the anchor.
	Once RecurrenceKind = "ONCE"
	// Weekly is every N weeks, on the anchor's weekday.
	Weekly RecurrenceKind = "WEEKLY"
	// MonthlyRecurrence is every N months on day D, falling back to the
	// month's last day.
	MonthlyRecurrence RecurrenceKind = "MONTHLY"
	// YearlyRecurrence is every year on the anchor's month and day, 29
	// February falling on 28 February in other years.
	YearlyRecurrence RecurrenceKind = "YEARLY"
)

// The limits of a recurrence.
const (
	MaxInterval   = 99
	MaxDayOfMonth = 31
)

// Recurrence is how a term repeats from its anchor, the term's from date.
// Interval is N for Weekly and MonthlyRecurrence, and DayOfMonth is D for
// MonthlyRecurrence; both are zero for the other kinds. A recorded
// recurrence is normalised (Normalised): its interval and day are filled
// in.
type Recurrence struct {
	Kind       RecurrenceKind `json:"kind"`
	Interval   int            `json:"interval,omitempty"`
	DayOfMonth int            `json:"dayofmonth,omitempty"`
}

// Normalised returns the recurrence as recorded from the anchor: an
// interval of 1 when it has none, and for MonthlyRecurrence the anchor's
// day when it has no D. It reports false for a recurrence that is invalid:
// an unknown kind, an interval or a D out of range, or either given to a
// kind that doesn't take it.
func (r Recurrence) Normalised(anchor time.Time) (Recurrence, bool) {
	switch r.Kind {
	case Once, YearlyRecurrence:
		return r, r.Interval == 0 && r.DayOfMonth == 0
	case Weekly:
		if r.DayOfMonth != 0 {
			return Recurrence{}, false
		}
	case MonthlyRecurrence:
		if r.DayOfMonth == 0 {
			r.DayOfMonth = anchor.Day()
		}

		if r.DayOfMonth < 1 || r.DayOfMonth > MaxDayOfMonth {
			return Recurrence{}, false
		}
	default:
		return Recurrence{}, false
	}

	if r.Interval == 0 {
		r.Interval = 1
	}

	if r.Interval < 1 || r.Interval > MaxInterval {
		return Recurrence{}, false
	}

	return r, true
}

// Dates returns the dates the recurrence produces from the anchor, in
// order: the anchor itself for Once; the anchor, then every N weeks, for
// Weekly; the first day D on or after the anchor, then every N months, for
// MonthlyRecurrence; the anchor, then every year on its month and day, for
// YearlyRecurrence. All but Once go on forever: the caller stops. The
// recurrence must be normalised.
func (r Recurrence) Dates(anchor time.Time) iter.Seq[time.Time] {
	anchor = DateOf(anchor)

	return func(yield func(time.Time) bool) {
		switch r.Kind {
		case Once:
			yield(anchor)
		case Weekly:
			for d := anchor; yield(d); d = d.AddDate(0, 0, 7*r.Interval) {
			}
		case MonthlyRecurrence:
			first := anchor.Year()*12 + int(anchor.Month()) - 1
			if dayIn(first, r.DayOfMonth).Before(anchor) {
				first++
			}

			for m := first; yield(dayIn(m, r.DayOfMonth)); m += r.Interval {
			}
		case YearlyRecurrence:
			for y := anchor.Year(); yield(yearly(y, anchor.Month(), anchor.Day())); y++ {
			}
		}
	}
}

// dayIn returns day d of the month counted from year 0 (year*12 + month -
// 1), or the month's last day when it is shorter.
func dayIn(month, d int) time.Time {
	year, m := month/12, time.Month(month%12+1)

	return time.Date(year, m, min(d, daysIn(year, m)), 0, 0, 0, 0, time.UTC)
}

// yearly returns the month and day in the year, 29 February falling on 28
// February in a year that isn't a leap year.
func yearly(year int, m time.Month, d int) time.Time {
	return time.Date(year, m, min(d, daysIn(year, m)), 0, 0, 0, 0, time.UTC)
}

func daysIn(year int, m time.Month) int {
	return time.Date(year, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// DateOf returns the UTC calendar date of t, at midnight UTC.
func DateOf(t time.Time) time.Time {
	t = t.UTC()

	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
