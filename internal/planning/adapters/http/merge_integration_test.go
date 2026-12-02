//go:build integration

package http_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// move places the Category under parent, or at the root level when parent
// is empty, then drains the deferred handlers.
func (f fixture) move(t *testing.T, category, parent string) {
	t.Helper()

	var to any
	if parent != "" {
		to = parent
	}

	f.app.Patch(t, f.path("/categories/"+category), f.token, map[string]any{"parent_id": to}).
		AssertStatus(t, http.StatusOK)
	f.app.Drain(t)
}

// plan writes a Budget's changes as "MONTHLY 2026-01 100.00" (or "END
// 2026-05") and its overrides as "2026-12 180.00".
func plan(b budget) (changes, overrides []string) {
	changes, overrides = []string{}, []string{}

	for _, c := range b.Changes {
		if c.Amount == nil {
			changes = append(changes, "END "+c.FromMonth)

			continue
		}

		changes = append(changes, c.Period+" "+c.FromMonth+" "+amountOf(*c.Amount))
	}

	for _, o := range b.Overrides {
		overrides = append(overrides, o.Month+" "+amountOf(o.Amount))
	}

	return changes, overrides
}

func (f fixture) assertPlan(t *testing.T, category string, changes, overrides []string) {
	t.Helper()

	b := f.getBudget(t, category)

	gotChanges, gotOverrides := plan(b)
	if !slices.Equal(gotChanges, changes) || !slices.Equal(gotOverrides, overrides) {
		t.Errorf("plan = %q, %q; want %q, %q", gotChanges, gotOverrides, changes, overrides)
	}
}

// Moving a budgeted root under another root's sub-Category merges its
// Budget into that root's, across its whole history; the moved Category is
// left without one, and moving it back out leaves it unbudgeted (budgets
// spec story 14, ADR-0028).
func TestMovingABudgetedRootMergesItsBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	food := f.category(t, "Food", "EXPENSE", "")
	groceries := f.category(t, "Groceries", "", food)
	dining := f.category(t, "Dining", "EXPENSE", "")

	f.changed(t, food, monthly("2026-01", "100"))
	f.changed(t, dining, monthly("2026-03", "50"))
	f.overridden(t, dining, "2026-12", "80")

	f.move(t, dining, groceries)

	f.assertPlan(t, food, []string{"MONTHLY 2026-01 100.00", "MONTHLY 2026-03 150.00"}, []string{"2026-12 180.00"})
	f.assertPlan(t, dining, []string{}, []string{})

	if feb := f.month(t, "2026-02").Expense.root(t, "Food"); amountOf(*feb.Planned) != "100.00" {
		t.Errorf("February Food = %+v, want 100.00 planned", feb)
	}

	march := f.month(t, "2026-03").Expense
	if food := march.root(t, "Food"); amountOf(*food.Planned) != "150.00" || amountOf(march.PlannedTotal) != "150.00" {
		t.Errorf("March = %+v, want Food's 150.00 the whole plan", march)
	}

	if march.has("Dining") {
		t.Errorf("March shows Dining as a root: %+v", march.Categories)
	}

	var list struct {
		Items []budget `json:"items"`
	}

	f.app.Get(t, f.path("/budgets"), f.token).AssertJSON(t, http.StatusOK, &list)

	if len(list.Items) != 1 || list.Items[0].CategoryID != food {
		t.Errorf("budgets = %+v, want Food's only", list.Items)
	}

	// Back out at the root level, it has no Budget, and Food keeps the sum.
	f.move(t, dining, "")

	f.assertPlan(t, dining, []string{}, []string{})
	f.assertPlan(t, food, []string{"MONTHLY 2026-01 100.00", "MONTHLY 2026-03 150.00"}, []string{"2026-12 180.00"})

	if dining := f.month(t, "2026-03").Expense; dining.has("Dining") {
		t.Errorf("March shows Dining, with neither a Budget nor activity: %+v", dining.Categories)
	}
}

// A monthly root absorbing a yearly Budget plans ÷ 12 each month, with the
// remainder in December.
func TestAMonthlyRootAbsorbsAYearlyBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	home := f.category(t, "Home", "EXPENSE", "")
	insurance := f.category(t, "Insurance", "EXPENSE", "")

	f.changed(t, home, monthly("2026-01", "100"))
	f.changed(t, insurance, yearly("2026-01", "1000"))

	f.move(t, insurance, home)

	f.assertPlan(t, home, []string{"MONTHLY 2026-01 183.33"}, []string{"2026-12 183.37"})
	f.assertPlan(t, insurance, []string{}, []string{})

	if y := f.year(t, "2026").Expense.root(t, "Home"); amountOf(*y.Planned) != "2200.00" {
		t.Errorf("Home in 2026 = %+v, want 2200.00 planned", y)
	}
}

// A yearly root absorbing a monthly Budget adds up its twelve months.
func TestAYearlyRootAbsorbsAMonthlyBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	car := f.category(t, "Car", "EXPENSE", "")
	fuel := f.category(t, "Fuel", "EXPENSE", "")

	f.changed(t, car, yearly("2026-01", "1200"))
	f.changed(t, fuel, monthly("2026-01", "50"))
	f.overridden(t, fuel, "2026-08", "150")

	f.move(t, fuel, car)

	f.assertPlan(t, car, []string{"YEARLY 2026-01 1900.00", "YEARLY 2027-01 1800.00"}, []string{})
	f.assertPlan(t, fuel, []string{}, []string{})

	if y := f.year(t, "2027").Expense.root(t, "Car"); amountOf(*y.Planned) != "1800.00" {
		t.Errorf("Car in 2027 = %+v, want 1800.00 planned", y)
	}
}
