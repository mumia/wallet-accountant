package domain_test

import (
	"slices"
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
)

// recordedOn is the term, recorded on the date.
func recordedOn(t domain.Term, day string) domain.Term {
	t.RecordedOn = date(day)

	return t
}

func TestMissingPayments(t *testing.T) {
	t.Parallel()

	monthly := recurrence(domain.MonthlyRecurrence, 1, 0)
	matched := domain.Settlement{Date: date("2027-02-25"), Kind: domain.SettlementMatched}
	skipped := domain.Settlement{Date: date("2027-02-25"), Kind: domain.SettlementSkipped}

	tests := []struct {
		name        string
		terms       []domain.Term
		window      int
		settlements []domain.Settlement
		today       string
		want        []string
	}{
		{
			name:   "nothing is overdue before the window has passed",
			terms:  []domain.Term{recordedOn(term("2027-01-25", "3000.00", monthly), "2027-01-01")},
			window: 5, today: "2027-01-30",
		},
		{
			name:   "each Occurrence more than the window ago is overdue",
			terms:  []domain.Term{recordedOn(term("2027-01-25", "3000.00", monthly), "2027-01-01")},
			window: 5, today: "2027-03-03",
			want: []string{"2027-01-25", "2027-02-25"},
		},
		{
			name:   "a window of 0 makes yesterday's overdue",
			terms:  []domain.Term{recordedOn(term("2027-01-25", "3000.00", monthly), "2027-01-01")},
			window: 0, today: "2027-01-26",
			want: []string{"2027-01-25"},
		},
		{
			name:   "Matched and Skipped Occurrences are settled",
			terms:  []domain.Term{recordedOn(term("2027-01-25", "3000.00", monthly), "2027-01-01")},
			window: 5, settlements: []domain.Settlement{matched}, today: "2027-03-03",
			want: []string{"2027-01-25"},
		},
		{
			name:   "a Skipped one too",
			terms:  []domain.Term{recordedOn(term("2027-01-25", "3000.00", monthly), "2027-01-01")},
			window: 5, settlements: []domain.Settlement{skipped}, today: "2027-03-03",
			want: []string{"2027-01-25"},
		},
		{
			name:   "history before the term was recorded raises none",
			terms:  []domain.Term{recordedOn(term("2026-10-25", "3000.00", monthly), "2027-01-10")},
			window: 5, today: "2027-03-03",
			want: []string{"2027-01-25", "2027-02-25"},
		},
		{
			name:   "an Occurrence on the day its term was recorded raises one",
			terms:  []domain.Term{recordedOn(term("2027-01-25", "3000.00", monthly), "2027-01-25")},
			window: 5, today: "2027-02-01",
			want: []string{"2027-01-25"},
		},
		{
			name: "a change from a past date is history for its own term only",
			terms: []domain.Term{
				recordedOn(term("2026-12-25", "3000.00", monthly), "2026-12-01"),
				recordedOn(term("2027-01-25", "3100.00", monthly), "2027-02-20"),
			},
			window: 5, today: "2027-03-03",
			want: []string{"2026-12-25", "2027-02-25"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s := domain.ScheduledTransactionState{
				Created: true, Schedule: domain.Schedule{Terms: tc.terms}, MatchingWindowDays: tc.window,
				Settlements: tc.settlements,
			}

			var got []string
			for _, o := range s.MissingPayments(date(tc.today)) {
				got = append(got, o.Date.Format(time.DateOnly))
			}

			if !slices.Equal(got, tc.want) {
				t.Errorf("MissingPayments(%s) = %v, want %v", tc.today, got, tc.want)
			}
		})
	}
}
