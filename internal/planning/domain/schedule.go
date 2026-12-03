package domain

import (
	"slices"
	"time"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// Term is what a Scheduled transaction expects from its From date until
// the next term's: the signed amount (positive is money in), its tolerance,
// the Category or the Counterpart Account, the Party and the recurrence,
// anchored at From. RecordedOn is the UTC date the term was recorded on,
// which isn't part of the term's definition.
type Term struct {
	From                 time.Time            `json:"from"`
	Amount               sharedkernel.Decimal `json:"amount"`
	Tolerance            sharedkernel.Decimal `json:"tolerance"`
	CategoryID           *sharedkernel.ID     `json:"categoryid,omitempty"`
	CounterpartAccountID *sharedkernel.ID     `json:"counterpartaccountid,omitempty"`
	Party                string               `json:"party,omitempty"`
	Recurrence           Recurrence           `json:"recurrence"`
	RecordedOn           time.Time            `json:"recordedon,omitzero"`
}

// sameDefinition reports whether both terms expect the same: the same
// amount, tolerance, Category or Counterpart Account, Party and
// recurrence. Their dates aren't compared.
func (t Term) sameDefinition(o Term) bool {
	return t.Amount.Equal(o.Amount) && t.Tolerance.Equal(o.Tolerance) &&
		sameID(t.CategoryID, o.CategoryID) && sameID(t.CounterpartAccountID, o.CounterpartAccountID) &&
		t.Party == o.Party && t.Recurrence == o.Recurrence
}

func sameID(a, b *sharedkernel.ID) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

// Schedule is a Scheduled transaction's terms as a pure value: its terms,
// sorted by From date, at most one from each date, and an optional end
// date. Each term produces the Occurrences dated from its From date up to,
// but not including, the next term's, and none after End.
type Schedule struct {
	Terms []Term     `json:"terms"`
	End   *time.Time `json:"end,omitempty"`
}

// Occurrence is one date a Scheduled transaction expects money on, with
// the term that produced it. An Occurrence is identified by its Scheduled
// transaction and its date.
type Occurrence struct {
	Date time.Time
	Term Term
}

// Start returns the date of the schedule's first term: the Scheduled
// transaction's start date.
func (s Schedule) Start() time.Time {
	if len(s.Terms) == 0 {
		return time.Time{}
	}

	return s.Terms[0].From
}

// termDates returns the dates term i produces, in order, up to (not
// including) the next term's From date and never after the end.
func (s Schedule) termDates(i int, yield func(Occurrence) bool) bool {
	t := s.Terms[i]

	for d := range t.Recurrence.Dates(t.From) {
		if i+1 < len(s.Terms) && !d.Before(s.Terms[i+1].From) {
			return true
		}

		if s.End != nil && d.After(*s.End) {
			return false
		}

		if !yield(Occurrence{Date: d, Term: t}) {
			return false
		}
	}

	return true
}

// occurrences yields every Occurrence of the schedule from the date on, in
// order; it stops at the end, or never for a schedule without one whose
// last term repeats.
func (s Schedule) occurrences(from time.Time, yield func(Occurrence) bool) {
	from = DateOf(from)

	for i := range s.Terms {
		if i+1 < len(s.Terms) && !s.Terms[i+1].From.After(from) {
			continue // the term ends before from
		}

		more := s.termDates(i, func(o Occurrence) bool {
			if o.Date.Before(from) {
				return true
			}

			return yield(o)
		})
		if !more {
			return
		}
	}
}

// OccurrencesBetween returns every Occurrence dated from from to to, both
// included, in order, each with the term that produced it.
func (s Schedule) OccurrencesBetween(from, to time.Time) []Occurrence {
	to = DateOf(to)

	var out []Occurrence

	s.occurrences(from, func(o Occurrence) bool {
		if o.Date.After(to) {
			return false
		}

		out = append(out, o)

		return true
	})

	return out
}

// NextFrom returns the first Occurrence dated on or after the date; false
// when there is none.
func (s Schedule) NextFrom(date time.Time) (Occurrence, bool) {
	var (
		next  Occurrence
		found bool
	)

	s.occurrences(date, func(o Occurrence) bool {
		next, found = o, true

		return false
	})

	return next, found
}

// EndAfter returns the date of the count-th Occurrence from the start,
// ignoring the end: what an end after count Occurrences is. A schedule
// with fewer Occurrences ends on its last one. count is at least 1.
func (s Schedule) EndAfter(count int) time.Time {
	var (
		last time.Time
		n    int
	)

	unended := Schedule{Terms: s.Terms}
	unended.occurrences(s.Start(), func(o Occurrence) bool {
		last, n = o.Date, n+1

		return n < count
	})

	return last
}

// With returns the schedule with the term from its From date onward: it
// replaces every term from that date on. It reports false, and returns s
// unchanged, when the term changes nothing: no later term is replaced, and
// the term in force on its date expects the same and produces the same
// dates from it.
func (s Schedule) With(t Term) (Schedule, bool) {
	i, _ := slices.BinarySearchFunc(s.Terms, t.From, func(e Term, d time.Time) int { return e.From.Compare(d) })

	next := Schedule{Terms: append(slices.Clone(s.Terms[:i]), t), End: s.End}

	if i == len(s.Terms) || (i == len(s.Terms)-1 && s.Terms[i].From.Equal(t.From)) {
		if s.sameFrom(next, t.From) {
			return s, false
		}
	}

	return next, true
}

// sameFrom reports whether both schedules expect the same from the date
// on: the same definitions on the same dates. Recurrences are periodic, so
// the first few dates settle it.
func (s Schedule) sameFrom(o Schedule, from time.Time) bool {
	const enough = 3

	collect := func(sch Schedule) []Occurrence {
		var out []Occurrence

		sch.occurrences(from, func(oc Occurrence) bool {
			out = append(out, oc)

			return len(out) < enough
		})

		return out
	}

	a, b := collect(Schedule{Terms: s.Terms}), collect(Schedule{Terms: o.Terms})

	return slices.EqualFunc(a, b, func(x, y Occurrence) bool {
		return x.Date.Equal(y.Date) && x.Term.sameDefinition(y.Term)
	})
}

// OccurrenceState is where an Occurrence stands, worked out when read.
type OccurrenceState string

// The Occurrence states.
const (
	// StateUpcoming is an Occurrence dated after today.
	StateUpcoming OccurrenceState = "UPCOMING"
	// StateDue is an Occurrence dated from today back to N days ago.
	StateDue OccurrenceState = "DUE"
	// StateOverdue is an Occurrence dated more than N days ago.
	StateOverdue OccurrenceState = "OVERDUE"
	// StateMatched is an Occurrence Matched to a Transaction.
	StateMatched OccurrenceState = "MATCHED"
	// StateSkipped is an Occurrence a member Skipped.
	StateSkipped OccurrenceState = "SKIPPED"
)

// The limits of the matching window, N, in days.
const (
	DefaultMatchingWindowDays = 5
	MaxMatchingWindowDays     = 31
)

// DateState returns the state of an unsettled Occurrence dated date, today
// being the UTC date: UPCOMING after today, DUE from today back to window
// days ago, OVERDUE before that.
func DateState(date, today time.Time, window int) OccurrenceState {
	date, today = DateOf(date), DateOf(today)

	switch {
	case date.After(today):
		return StateUpcoming
	case !date.Before(today.AddDate(0, 0, -window)):
		return StateDue
	default:
		return StateOverdue
	}
}
