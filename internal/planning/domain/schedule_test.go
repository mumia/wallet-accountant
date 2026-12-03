package domain_test

import (
	"slices"
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
)

func date(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}

	return d
}

func recurrence(kind domain.RecurrenceKind, interval, day int) domain.Recurrence {
	return domain.Recurrence{Kind: kind, Interval: interval, DayOfMonth: day}
}

// term is a normalised term from the date, expecting the amount.
func term(from, value string, r domain.Recurrence) domain.Term {
	n, ok := r.Normalised(date(from))
	if !ok {
		panic("invalid recurrence")
	}

	return domain.Term{From: date(from), Amount: *amount(value), Recurrence: n}
}

func occurrenceDates(os []domain.Occurrence) []string {
	out := make([]string, 0, len(os))
	for _, o := range os {
		out = append(out, o.Date.Format(time.DateOnly))
	}

	return out
}

func TestRecurrenceDates(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		recurrence domain.Recurrence
		anchor     string
		until      string
		want       []string
	}{
		"monthly on the 31st through February, in a leap year, and April": {
			recurrence(domain.MonthlyRecurrence, 0, 31), "2028-01-31", "2028-05-31",
			[]string{"2028-01-31", "2028-02-29", "2028-03-31", "2028-04-30", "2028-05-31"},
		},
		"monthly on the 31st through February in another year": {
			recurrence(domain.MonthlyRecurrence, 0, 0), "2027-01-31", "2027-03-31",
			[]string{"2027-01-31", "2027-02-28", "2027-03-31"},
		},
		"every 2 months from a mid-month anchor, on its own day": {
			recurrence(domain.MonthlyRecurrence, 2, 0), "2027-01-15", "2027-09-30",
			[]string{"2027-01-15", "2027-03-15", "2027-05-15", "2027-07-15", "2027-09-15"},
		},
		"every 2 months on a day before the anchor's starts the next month": {
			recurrence(domain.MonthlyRecurrence, 2, 5), "2027-01-15", "2027-06-30",
			[]string{"2027-02-05", "2027-04-05", "2027-06-05"},
		},
		"every 2 weeks, on the anchor's weekday": {
			recurrence(domain.Weekly, 2, 0), "2027-01-06", "2027-02-17",
			[]string{"2027-01-06", "2027-01-20", "2027-02-03", "2027-02-17"},
		},
		"yearly on 29 February": {
			recurrence(domain.YearlyRecurrence, 0, 0), "2028-02-29", "2032-12-31",
			[]string{"2028-02-29", "2029-02-28", "2030-02-28", "2031-02-28", "2032-02-29"},
		},
		"once": {
			recurrence(domain.Once, 0, 0), "2027-03-10", "2030-01-01", []string{"2027-03-10"},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := domain.Schedule{Terms: []domain.Term{term(tt.anchor, "-10.00", tt.recurrence)}}

			if got := occurrenceDates(s.OccurrencesBetween(date(tt.anchor), date(tt.until))); !slices.Equal(got, tt.want) {
				t.Errorf("dates = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNormalisingARecurrence(t *testing.T) {
	t.Parallel()

	anchor := date("2027-01-20")

	valid := map[string]struct {
		in, want domain.Recurrence
	}{
		"once":                       {recurrence(domain.Once, 0, 0), recurrence(domain.Once, 0, 0)},
		"weekly takes an interval 1": {recurrence(domain.Weekly, 0, 0), recurrence(domain.Weekly, 1, 0)},
		"monthly takes the anchor's day": {
			recurrence(domain.MonthlyRecurrence, 3, 0), recurrence(domain.MonthlyRecurrence, 3, 20),
		},
		"monthly keeps its day":   {recurrence(domain.MonthlyRecurrence, 0, 31), recurrence(domain.MonthlyRecurrence, 1, 31)},
		"weekly every 99 weeks":   {recurrence(domain.Weekly, 99, 0), recurrence(domain.Weekly, 99, 0)},
		"yearly has no interval":  {recurrence(domain.YearlyRecurrence, 0, 0), recurrence(domain.YearlyRecurrence, 0, 0)},
		"monthly on the 1st only": {recurrence(domain.MonthlyRecurrence, 1, 1), recurrence(domain.MonthlyRecurrence, 1, 1)},
	}

	for name, tt := range valid {
		if got, ok := tt.in.Normalised(anchor); !ok || got != tt.want {
			t.Errorf("%s: Normalised = %+v, %v, want %+v", name, got, ok, tt.want)
		}
	}

	invalid := map[string]domain.Recurrence{
		"an unknown kind":         recurrence("DAILY", 0, 0),
		"an interval of 100":      recurrence(domain.Weekly, 100, 0),
		"a negative interval":     recurrence(domain.MonthlyRecurrence, -1, 0),
		"a day of 32":             recurrence(domain.MonthlyRecurrence, 1, 32),
		"a negative day":          recurrence(domain.MonthlyRecurrence, 1, -1),
		"a weekly day":            recurrence(domain.Weekly, 1, 5),
		"a once interval":         recurrence(domain.Once, 2, 0),
		"a yearly interval":       recurrence(domain.YearlyRecurrence, 2, 0),
		"a yearly day of month":   recurrence(domain.YearlyRecurrence, 0, 5),
		"a once day of the month": recurrence(domain.Once, 0, 5),
	}

	for name, r := range invalid {
		if got, ok := r.Normalised(anchor); ok {
			t.Errorf("%s: Normalised = %+v, want refused", name, got)
		}
	}
}

func TestSchedules(t *testing.T) {
	t.Parallel()

	monthlyOn25 := recurrence(domain.MonthlyRecurrence, 0, 25)
	start := term("2027-01-25", "3000.00", monthlyOn25)

	t.Run("an end date between Occurrences", func(t *testing.T) {
		t.Parallel()

		s := domain.Schedule{Terms: []domain.Term{start}, End: new(date("2027-04-10"))}

		got := occurrenceDates(s.OccurrencesBetween(date("2027-01-01"), date("2027-12-31")))
		if want := []string{"2027-01-25", "2027-02-25", "2027-03-25"}; !slices.Equal(got, want) {
			t.Errorf("dates = %v, want %v", got, want)
		}
	})

	t.Run("an end date on an Occurrence keeps it", func(t *testing.T) {
		t.Parallel()

		s := domain.Schedule{Terms: []domain.Term{start}, End: new(date("2027-02-25"))}

		got := occurrenceDates(s.OccurrencesBetween(date("2027-01-01"), date("2027-12-31")))
		if want := []string{"2027-01-25", "2027-02-25"}; !slices.Equal(got, want) {
			t.Errorf("dates = %v, want %v", got, want)
		}
	})

	t.Run("EndAfter(12)", func(t *testing.T) {
		t.Parallel()

		s := domain.Schedule{Terms: []domain.Term{start}}
		if got := s.EndAfter(12); !got.Equal(date("2027-12-25")) {
			t.Errorf("EndAfter(12) = %v, want 2027-12-25", got)
		}

		once := domain.Schedule{Terms: []domain.Term{term("2027-03-01", "-5.00", recurrence(domain.Once, 0, 0))}}
		if got := once.EndAfter(3); !got.Equal(date("2027-03-01")) {
			t.Errorf("once EndAfter(3) = %v, want its only Occurrence", got)
		}
	})

	t.Run("a change from a date keeps the earlier Occurrences and replaces the later terms", func(t *testing.T) {
		t.Parallel()

		s := domain.Schedule{Terms: []domain.Term{start}}
		s, _ = s.With(term("2027-06-25", "3100.00", monthlyOn25))
		s, _ = s.With(term("2027-09-25", "3300.00", monthlyOn25))

		s, changed := s.With(term("2027-04-25", "3200.00", monthlyOn25))
		if !changed || len(s.Terms) != 2 {
			t.Fatalf("schedule = %+v, %v, want the first term and the change", s, changed)
		}

		got := s.OccurrencesBetween(date("2027-02-01"), date("2027-11-30"))
		want := map[string]string{
			"2027-02-25": "3000", "2027-03-25": "3000", "2027-04-25": "3200", "2027-06-25": "3200",
			"2027-09-25": "3200", "2027-11-25": "3200",
		}

		if len(got) != 10 {
			t.Fatalf("occurrences = %v, want 10", occurrenceDates(got))
		}

		for _, o := range got {
			if w, ok := want[o.Date.Format(time.DateOnly)]; ok && !o.Term.Amount.Equal(*amount(w)) {
				t.Errorf("%s expects %s, want %s", o.Date.Format(time.DateOnly), o.Term.Amount, w)
			}
		}
	})

	t.Run("a change re-anchors the recurrence", func(t *testing.T) {
		t.Parallel()

		s := domain.Schedule{Terms: []domain.Term{term("2027-01-06", "-20.00", recurrence(domain.Weekly, 2, 0))}}
		s, _ = s.With(term("2027-01-25", "-20.00", recurrence(domain.Weekly, 2, 0)))

		got := occurrenceDates(s.OccurrencesBetween(date("2027-01-01"), date("2027-02-28")))
		if want := []string{"2027-01-06", "2027-01-20", "2027-01-25", "2027-02-08", "2027-02-22"}; !slices.Equal(got, want) {
			t.Errorf("dates = %v, want %v", got, want)
		}
	})

	t.Run("a change from a later date in step with the term in force changes nothing", func(t *testing.T) {
		t.Parallel()

		s := domain.Schedule{Terms: []domain.Term{start}}

		if _, changed := s.With(term("2027-05-25", "3000.00", monthlyOn25)); changed {
			t.Error("the same term in step changed the schedule")
		}

		if _, changed := s.With(term("2027-01-25", "3000", monthlyOn25)); changed {
			t.Error("the same term from its own date changed the schedule")
		}

		if _, changed := s.With(term("2027-05-26", "3000.00", recurrence(domain.MonthlyRecurrence, 0, 26))); !changed {
			t.Error("a change of day changed nothing")
		}

		weekly := domain.Schedule{Terms: []domain.Term{term("2027-01-06", "-20.00", recurrence(domain.Weekly, 2, 0))}}
		if _, changed := weekly.With(term("2027-01-13", "-20.00", recurrence(domain.Weekly, 2, 0))); !changed {
			t.Error("a change out of step changed nothing")
		}
	})

	t.Run("a change replacing a later term is a change", func(t *testing.T) {
		t.Parallel()

		s := domain.Schedule{Terms: []domain.Term{start}}
		s, _ = s.With(term("2027-06-25", "3100.00", monthlyOn25))

		if _, changed := s.With(term("2027-03-25", "3000.00", monthlyOn25)); !changed {
			t.Error("dropping the later term changed nothing")
		}
	})

	t.Run("the next Occurrence", func(t *testing.T) {
		t.Parallel()

		s := domain.Schedule{Terms: []domain.Term{start}, End: new(date("2027-03-31"))}

		if next, ok := s.NextFrom(date("2027-02-26")); !ok || !next.Date.Equal(date("2027-03-25")) {
			t.Errorf("NextFrom = %v, %v, want 2027-03-25", next.Date, ok)
		}

		if next, ok := s.NextFrom(date("2027-03-26")); ok {
			t.Errorf("NextFrom after the end = %v, want none", next.Date)
		}
	})
}

func TestOccurrenceStates(t *testing.T) {
	t.Parallel()

	today := date("2027-03-10")

	tests := []struct {
		date   string
		window int
		want   domain.OccurrenceState
	}{
		{"2027-03-11", 5, domain.StateUpcoming},
		{"2027-03-10", 5, domain.StateDue},
		{"2027-03-05", 5, domain.StateDue},     // day N
		{"2027-03-04", 5, domain.StateOverdue}, // day N+1
		{"2027-03-10", 0, domain.StateDue},
		{"2027-03-09", 0, domain.StateOverdue},
	}

	for _, tt := range tests {
		if got := domain.DateState(date(tt.date), today, tt.window); got != tt.want {
			t.Errorf("DateState(%s, window %d) = %s, want %s", tt.date, tt.window, got, tt.want)
		}
	}
}
