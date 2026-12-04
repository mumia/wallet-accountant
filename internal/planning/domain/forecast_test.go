package domain_test

import (
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

var card = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000a3")

// on is the Occurrence of value on the Account on the date.
func on(account sharedkernel.ID, day, value string) domain.Projected {
	return domain.Projected{AccountID: account, Date: date(day), Amount: *amount(value)}
}

// moving is the Scheduled Transfer of value on the Account, from or to the
// Counterpart Account, on the date.
func moving(account, counterpart sharedkernel.ID, day, value string) domain.Projected {
	p := on(account, day, value)
	p.CounterpartAccountID = &counterpart

	return p
}

func TestForecast(t *testing.T) {
	t.Parallel()

	today := date("2027-01-15")

	tests := map[string]struct {
		balances    map[sharedkernel.ID]sharedkernel.Decimal
		occurrences []domain.Projected
		// want is each Account's balance on some days.
		want map[sharedkernel.ID]map[string]string
		// lowest is each Account's lowest point: its date and balance.
		lowest map[sharedkernel.ID][2]string
	}{
		"a starting balance alone stays flat": {
			balances: map[sharedkernel.ID]sharedkernel.Decimal{mainAccount: *amount("100.00")},
			want:     map[sharedkernel.ID]map[string]string{mainAccount: {"2027-01-15": "100.00", "2028-01-15": "100.00"}},
			lowest:   map[sharedkernel.ID][2]string{mainAccount: {"2027-01-15", "100.00"}},
		},
		"a starting balance plus upcoming Occurrences": {
			balances: map[sharedkernel.ID]sharedkernel.Decimal{mainAccount: *amount("100.00")},
			occurrences: []domain.Projected{
				on(mainAccount, "2027-02-01", "-800.00"),
				on(mainAccount, "2027-01-25", "3000.00"),
				on(mainAccount, "2027-01-25", "-50.00"),
			},
			want: map[sharedkernel.ID]map[string]string{mainAccount: {
				"2027-01-15": "100.00", "2027-01-24": "100.00", "2027-01-25": "3050.00", "2027-02-01": "2250.00",
				"2028-01-15": "2250.00",
			}},
			lowest: map[sharedkernel.ID][2]string{mainAccount: {"2027-01-15", "100.00"}},
		},
		"an overdue or due Occurrence lands today": {
			balances: map[sharedkernel.ID]sharedkernel.Decimal{mainAccount: *amount("100.00")},
			occurrences: []domain.Projected{
				on(mainAccount, "2026-11-01", "-30.00"),
				on(mainAccount, "2027-01-14", "-20.00"),
			},
			want:   map[sharedkernel.ID]map[string]string{mainAccount: {"2027-01-15": "50.00"}},
			lowest: map[sharedkernel.ID][2]string{mainAccount: {"2027-01-15", "50.00"}},
		},
		"an Occurrence on the last day counts, one after it doesn't": {
			balances: map[sharedkernel.ID]sharedkernel.Decimal{mainAccount: *amount("100.00")},
			occurrences: []domain.Projected{
				on(mainAccount, "2028-01-15", "-10.00"),
				on(mainAccount, "2028-01-16", "-1000.00"),
			},
			want:   map[sharedkernel.ID]map[string]string{mainAccount: {"2028-01-14": "100.00", "2028-01-15": "90.00"}},
			lowest: map[sharedkernel.ID][2]string{mainAccount: {"2028-01-15", "90.00"}},
		},
		"a Scheduled Transfer moves both Accounts": {
			balances: map[sharedkernel.ID]sharedkernel.Decimal{
				mainAccount: *amount("1000.00"), savings: *amount("0.00"),
			},
			occurrences: []domain.Projected{moving(mainAccount, savings, "2027-02-01", "-500.00")},
			want: map[sharedkernel.ID]map[string]string{
				mainAccount: {"2027-01-31": "1000.00", "2027-02-01": "500.00"},
				savings:     {"2027-01-31": "0.00", "2027-02-01": "500.00"},
			},
			lowest: map[sharedkernel.ID][2]string{
				mainAccount: {"2027-02-01", "500.00"},
				savings:     {"2027-01-15", "0.00"},
			},
		},
		"the lowest point is the first of equal lows": {
			balances: map[sharedkernel.ID]sharedkernel.Decimal{mainAccount: *amount("100.00")},
			occurrences: []domain.Projected{
				on(mainAccount, "2027-02-01", "-150.00"),
				on(mainAccount, "2027-02-10", "150.00"),
				on(mainAccount, "2027-03-01", "-150.00"),
			},
			lowest: map[sharedkernel.ID][2]string{mainAccount: {"2027-02-01", "-50.00"}},
		},
		"an Account with no balance has no series, and a Transfer into it moves only the other": {
			balances: map[sharedkernel.ID]sharedkernel.Decimal{mainAccount: *amount("1000.00")},
			occurrences: []domain.Projected{
				moving(mainAccount, card, "2027-02-01", "-200.00"),
				on(card, "2027-02-02", "-10.00"),
			},
			want:   map[sharedkernel.ID]map[string]string{mainAccount: {"2027-02-01": "800.00"}},
			lowest: map[sharedkernel.ID][2]string{mainAccount: {"2027-02-01", "800.00"}},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := domain.Forecast(today.Add(13*time.Hour), tt.balances, tt.occurrences)

			if len(got) != len(tt.balances) {
				t.Fatalf("got %d series, want %d", len(got), len(tt.balances))
			}

			for account, s := range got {
				if n := len(s.Points); n != 366 { // 2027-01-15 to 2028-01-15, both included
					t.Fatalf("%s: got %d points, want 366", account, n)
				}

				if first, last := s.Points[0].Date, s.Points[len(s.Points)-1].Date; !first.Equal(today) ||
					!last.Equal(date("2028-01-15")) {
					t.Fatalf("%s: runs from %s to %s", account, first, last)
				}

				for day, want := range tt.want[account] {
					p := s.Points[int(date(day).Sub(today).Hours()/24)]
					if !p.Date.Equal(date(day)) || !p.Balance.Equal(*amount(want)) {
						t.Errorf("%s on %s: got %s on %s, want %s", account, day, p.Balance, p.Date, want)
					}
				}

				if want, ok := tt.lowest[account]; ok &&
					(!s.Lowest.Date.Equal(date(want[0])) || !s.Lowest.Balance.Equal(*amount(want[1]))) {
					t.Errorf("%s: lowest %s on %s, want %s on %s", account, s.Lowest.Balance, s.Lowest.Date,
						want[1], want[0])
				}
			}
		})
	}
}

func TestForecastTotal(t *testing.T) {
	t.Parallel()

	today := date("2027-01-15")
	series := domain.Forecast(today, map[sharedkernel.ID]sharedkernel.Decimal{
		mainAccount: *amount("100.00"), card: *amount("-300.00"),
	}, []domain.Projected{
		on(mainAccount, "2027-01-25", "3000.00"),
		on(card, "2027-01-20", "-100.00"),
	})

	total := domain.Total(today, []domain.Series{series[mainAccount], series[card]})

	for day, want := range map[string]string{"2027-01-15": "-200.00", "2027-01-20": "-300.00", "2027-01-25": "2700.00"} {
		p := total.Points[int(date(day).Sub(today).Hours()/24)]
		if !p.Balance.Equal(*amount(want)) {
			t.Errorf("on %s: got %s, want %s", day, p.Balance, want)
		}
	}

	if !total.Lowest.Date.Equal(date("2027-01-20")) || !total.Lowest.Balance.Equal(*amount("-300.00")) {
		t.Errorf("lowest %s on %s, want -300.00 on 2027-01-20", total.Lowest.Balance, total.Lowest.Date)
	}

	empty := domain.Total(today, nil)
	if len(empty.Points) != 366 || !empty.Lowest.Date.Equal(today) || !empty.Lowest.Balance.IsZero() {
		t.Errorf("an empty total: %d points, lowest %s on %s", len(empty.Points), empty.Lowest.Balance,
			empty.Lowest.Date)
	}
}
