//go:build integration

package http_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// A yearly Budget is planned in the year view only: a month shows its
// actual and period, with no plan and outside the nets; the year view adds
// up monthly and yearly roots alike (budgets spec stories 2 and 10).
func TestYearlyBudgetsAndTheYearView(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	food := f.category(t, "Food", "EXPENSE", "")
	insurance := f.category(t, "Insurance", "EXPENSE", "")
	salary := f.category(t, "Salary", "INCOME", "")
	f.category(t, "Gifts", "INCOME", "")

	set := f.changed(t, insurance, yearly("2026-01", "1200.00"))
	if c := set.Budget.Changes; len(c) != 1 || c[0].Period != "YEARLY" || amountOf(*c[0].Amount) != "1200.00" {
		t.Fatalf("changed = %+v, want 1200.00 a year from 2026", set)
	}

	f.changed(t, food, monthly("2026-01", "100"))
	f.changed(t, food, monthly("2026-07", "110"))
	f.changed(t, salary, monthly("2026-01", "3000"))
	f.cash(t, f.wallet, "2026-02-14", eur("-1150.00"), insurance)
	f.cash(t, f.wallet, "2026-02-20", eur("-40.00"), food)
	f.cash(t, f.wallet, "2026-03-02", eur("-30.00"), food)

	feb := f.month(t, "2026-02")

	ins := feb.Expense.root(t, "Insurance")
	if ins.Period == nil || *ins.Period != "YEARLY" || ins.Planned != nil || ins.Remaining != nil ||
		amountOf(ins.Actual) != "1150.00" {
		t.Errorf("February Insurance = %+v, want YEARLY, its 1150.00 actual and no plan", ins)
	}

	if amountOf(feb.Expense.PlannedTotal) != "100.00" || amountOf(feb.PlannedNet) != "2900.00" ||
		amountOf(feb.ActualNet) != "-40.00" {
		t.Errorf("February: expense planned %s, nets %s / %s; want 100.00, 2900.00 and -40.00 (Insurance left out)",
			feb.Expense.PlannedTotal.Amount, feb.PlannedNet.Amount, feb.ActualNet.Amount)
	}

	// A yearly root with no activity in the month is still shown: it has a
	// Budget in force.
	if mar := f.month(t, "2026-03"); !mar.Expense.has("Insurance") {
		t.Errorf("March = %+v, want Insurance shown", mar.Expense)
	}

	y := f.year(t, "2026")

	if y.Year != 2026 || y.Currency != "EUR" {
		t.Errorf("year = %d %s, want 2026 EUR", y.Year, y.Currency)
	}

	fd := y.Expense.root(t, "Food")
	if fd.Period == nil || *fd.Period != "MONTHLY" || amountOf(*fd.Planned) != "1260.00" ||
		amountOf(fd.Actual) != "70.00" || amountOf(*fd.Remaining) != "1190.00" {
		t.Errorf("Food in 2026 = %+v, want MONTHLY, 1260.00 planned (6 × 100 + 6 × 110), 70.00 actual", fd)
	}

	ins = y.Expense.root(t, "Insurance")
	if ins.Period == nil || *ins.Period != "YEARLY" || amountOf(*ins.Planned) != "1200.00" ||
		amountOf(*ins.Remaining) != "50.00" {
		t.Errorf("Insurance in 2026 = %+v, want YEARLY, 1200.00 planned, 50.00 remaining", ins)
	}

	if amountOf(y.Expense.PlannedTotal) != "2460.00" || amountOf(y.Expense.ActualTotal) != "1220.00" ||
		amountOf(y.Income.PlannedTotal) != "36000.00" || amountOf(y.PlannedNet) != "33540.00" ||
		amountOf(y.ActualNet) != "-1220.00" {
		t.Errorf("2026 totals = %+v / %+v, nets %s / %s", y.Income, y.Expense, y.PlannedNet.Amount, y.ActualNet.Amount)
	}

	if y.Income.has("Gifts") {
		t.Errorf("2026 income = %+v, want no Gifts: neither a Budget nor activity", y.Income)
	}

	if prior := f.year(t, "2025"); len(prior.Expense.Categories) != 0 || len(prior.Income.Categories) != 0 {
		t.Errorf("2025 = %+v, want nothing", prior)
	}

	f.app.Get(t, f.path("/budget-years/26"), f.token).AssertProblem(t, http.StatusBadRequest, "about:blank")
}

// A Category switches between monthly and yearly only from a January, and
// a year is never both (budgets spec "Validation").
func TestSwitchingBetweenMonthlyAndYearly(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	car := f.category(t, "Car", "EXPENSE", "")

	f.changed(t, car, monthly("2026-01", "100"))
	f.changed(t, car, yearly("2027-01", "1500"))
	f.changed(t, car, monthly("2028-01", "90"))

	b := f.getBudget(t, car)
	if len(b.Changes) != 3 || b.Changes[1].Period != "YEARLY" || b.Changes[2].Period != "MONTHLY" {
		t.Errorf("budget = %+v, want monthly, yearly from 2027, monthly from 2028", b)
	}

	for y, want := range map[string]string{"2026": "1200.00", "2027": "1500.00", "2028": "1080.00"} {
		if r := f.year(t, y).Expense.root(t, "Car"); r.Planned == nil || amountOf(*r.Planned) != want {
			t.Errorf("Car in %s = %+v, want %s planned", y, r, want)
		}
	}

	if r := f.month(t, "2027-05").Expense.root(t, "Car"); r.Planned != nil || *r.Period != "YEARLY" {
		t.Errorf("Car in 2027-05 = %+v, want yearly, with no plan", r)
	}

	for name, body := range map[string]map[string]any{
		"yearly from a June":     yearly("2028-06", "1000"),
		"to monthly mid-year":    monthly("2027-04", "100"),
		"a monthly end mid-year": ending("2027-04"),
		"a yearly end mid-year":  {"from_month": "2027-04", "period": "YEARLY"},
	} {
		t.Run(name, func(t *testing.T) {
			r := f.changeBudget(t, car, body)
			r.AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-budget")

			var p struct {
				Reason string `json:"reason"`
			}

			if err := json.Unmarshal(r.Body, &p); err != nil || p.Reason != "NOT_FROM_JANUARY" {
				t.Errorf("reason = %q, want NOT_FROM_JANUARY; body: %s", p.Reason, r.Body)
			}
		})
	}

	if b := f.getBudget(t, car); len(b.Changes) != 3 {
		t.Errorf("budget = %+v, want the refused changes left out", b)
	}
}
