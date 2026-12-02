//go:build integration

package http_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

func (f fixture) overridden(t *testing.T, category, month, amount string) budget {
	t.Helper()

	var b budget
	f.setOverride(t, category, month, amount).AssertJSON(t, http.StatusOK, &b)

	return b
}

func overrideMonths(overrides []budgetOverride) []string {
	out := make([]string, 0, len(overrides))
	for _, o := range overrides {
		out = append(out, o.Month)
	}

	return out
}

func sameMonths(got []budgetOverride, want ...string) bool {
	return slices.Equal(overrideMonths(got), want)
}

// An override wins over the recurring amount in its month, survives a
// change to the recurring amount, can be 0, and is cleared; the views mark
// it, and the year view adds it up (budgets spec story 7).
func TestAMonthOverride(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	food := f.category(t, "Food", "EXPENSE", "")

	f.changed(t, food, monthly("2026-01", "100"))

	b := f.overridden(t, food, "2026-12", "250")
	if len(b.Overrides) != 1 || b.Overrides[0].Month != "2026-12" || amountOf(b.Overrides[0].Amount) != "250.00" {
		t.Fatalf("budget = %+v, want December's 250.00 override", b)
	}

	f.overridden(t, food, "2026-08", "0")

	// The same override again changes nothing.
	f.overridden(t, food, "2026-12", "250.00")

	// A change to the recurring amount keeps the overrides.
	changed := f.changed(t, food, monthly("2026-06", "110"))
	if !sameMonths(changed.Budget.Overrides, "2026-08", "2026-12") || len(changed.DroppedOverrides) != 0 {
		t.Errorf("changed = %+v, want both overrides kept and none dropped", changed)
	}

	dec := f.month(t, "2026-12").Expense.root(t, "Food")
	if !dec.Overridden || amountOf(*dec.Planned) != "250.00" {
		t.Errorf("December Food = %+v, want the 250.00 override", dec)
	}

	if nov := f.month(t, "2026-11").Expense.root(t, "Food"); nov.Overridden || amountOf(*nov.Planned) != "110.00" {
		t.Errorf("November Food = %+v, want the recurring 110.00", nov)
	}

	if aug := f.month(t, "2026-08").Expense.root(t, "Food"); !aug.Overridden || amountOf(*aug.Planned) != "0.00" {
		t.Errorf("August Food = %+v, want the 0.00 override", aug)
	}

	// 5 × 100 + 5 × 110 (June to November, less August) + 0 + 250.
	y := f.year(t, "2026").Expense.root(t, "Food")
	if !y.Overridden || amountOf(*y.Planned) != "1300.00" {
		t.Errorf("Food in 2026 = %+v, want 1300.00 planned and overridden", y)
	}

	if y := f.year(t, "2027").Expense.root(t, "Food"); y.Overridden {
		t.Errorf("Food in 2027 = %+v, want not overridden", y)
	}

	f.clearOverride(t, food, "2026-12").AssertStatus(t, http.StatusNoContent)

	if dec := f.month(t, "2026-12").Expense.root(t, "Food"); dec.Overridden || amountOf(*dec.Planned) != "110.00" {
		t.Errorf("December Food after the clear = %+v, want the recurring 110.00", dec)
	}

	// Clearing a month with no override is fine too.
	f.clearOverride(t, food, "2026-12").AssertStatus(t, http.StatusNoContent)
	f.clearOverride(t, food, "2030-01").AssertStatus(t, http.StatusNoContent)

	if b := f.getBudget(t, food); !sameMonths(b.Overrides, "2026-08") {
		t.Errorf("budget = %+v, want only August's override left", b)
	}
}

// A switch to yearly drops the overrides from its January on, and an end
// those from its month on; the response lists them (budgets spec
// "Periods and plans").
func TestAChangeDropsTheOverridesItLeavesWithoutAMonthlyBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	car := f.category(t, "Car", "EXPENSE", "")
	food := f.category(t, "Food", "EXPENSE", "")

	f.changed(t, car, monthly("2026-01", "100"))
	f.overridden(t, car, "2026-12", "150")
	f.overridden(t, car, "2027-03", "90")
	f.overridden(t, car, "2028-06", "80")

	switched := f.changed(t, car, yearly("2027-01", "1200"))
	if !sameMonths(switched.DroppedOverrides, "2027-03", "2028-06") ||
		amountOf(switched.DroppedOverrides[0].Amount) != "90.00" || !sameMonths(switched.Budget.Overrides, "2026-12") {
		t.Errorf("switched = %+v, want 2027-03 and 2028-06 dropped, 2026-12 kept", switched)
	}

	f.changed(t, food, monthly("2026-01", "100"))
	f.overridden(t, food, "2026-04", "90")
	f.overridden(t, food, "2026-05", "80")
	f.overridden(t, food, "2026-12", "150")

	ended := f.changed(t, food, ending("2026-05"))
	if !sameMonths(ended.DroppedOverrides, "2026-05", "2026-12") || !sameMonths(ended.Budget.Overrides, "2026-04") {
		t.Errorf("ended = %+v, want 2026-05 and 2026-12 dropped, 2026-04 kept", ended)
	}

	// Resuming the Budget doesn't bring the dropped overrides back.
	f.changed(t, food, monthly("2026-05", "100"))

	if dec := f.month(t, "2026-12").Expense.root(t, "Food"); dec.Overridden || amountOf(*dec.Planned) != "100.00" {
		t.Errorf("December Food = %+v, want the recurring 100.00", dec)
	}
}

// An override needs a monthly Budget that month, and is checked as a
// change is (budgets spec "Validation").
func TestAnOverrideIsRefused(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newFixture(t, app, "alice")
	bob := newFixture(t, app, "bob")
	food := f.category(t, "Food", "EXPENSE", "")
	groceries := f.category(t, "Groceries", "", food)
	insurance := f.category(t, "Insurance", "EXPENSE", "")
	gifts := f.category(t, "Gifts", "INCOME", "")
	uncategorised := f.internal(t, "Uncategorised")
	bobs := bob.category(t, "Food", "EXPENSE", "")

	f.changed(t, food, monthly("2026-01", "100"))
	f.changed(t, food, ending("2027-01"))
	f.changed(t, insurance, yearly("2026-01", "1200"))

	for name, tc := range map[string]struct {
		category, month, amount, reason string
	}{
		"no Budget":         {gifts, "2026-03", "10", "NOT_MONTHLY"},
		"before the Budget": {food, "2025-12", "10", "NOT_MONTHLY"},
		"after an end":      {food, "2027-02", "10", "NOT_MONTHLY"},
		"a yearly Budget":   {insurance, "2026-03", "10", "NOT_MONTHLY"},
		"a sub-Category":    {groceries, "2026-03", "10", "NOT_A_ROOT_CATEGORY"},
		"a negative amount": {food, "2026-03", "-0.01", "NEGATIVE_AMOUNT"},
		"too many decimals": {food, "2026-03", "10.001", "INVALID_AMOUNT"},
	} {
		t.Run(name, func(t *testing.T) {
			r := f.setOverride(t, tc.category, tc.month, tc.amount)
			r.AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-budget")

			var p struct {
				Reason string `json:"reason"`
			}

			if err := json.Unmarshal(r.Body, &p); err != nil || p.Reason != tc.reason {
				t.Errorf("reason = %q, want %s; body: %s", p.Reason, tc.reason, r.Body)
			}
		})
	}

	f.app.Put(t, f.path("/budgets/"+food+"/overrides/2026-03"), f.token,
		map[string]any{"amount": map[string]any{"amount": 10, "currency": "USD"}}).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-budget")
	f.setOverride(t, uncategorised, "2026-03", "1").
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/internal-category")
	f.setOverride(t, bobs, "2026-03", "1").
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-category")
	f.setOverride(t, food, "2026-13", "1").AssertProblem(t, http.StatusBadRequest, "about:blank")

	f.clearOverride(t, bobs, "2026-03").
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-category")
	f.clearOverride(t, food, "2026-13").AssertProblem(t, http.StatusBadRequest, "about:blank")
	f.clearOverride(t, uncategorised, "2026-03").AssertStatus(t, http.StatusNoContent)

	if b := f.getBudget(t, food); len(b.Overrides) != 0 {
		t.Errorf("budget = %+v, want nothing recorded", b)
	}

	// Another Household's member doesn't reach alice's Budgets.
	f.app.Put(t, f.path("/budgets/"+food+"/overrides/2026-03"), bob.token, map[string]any{"amount": eur("1")}).
		AssertProblem(t, http.StatusNotFound, "about:blank")
	f.app.Do(t, http.MethodDelete, f.path("/budgets/"+food+"/overrides/2026-03"), bob.token, nil).
		AssertProblem(t, http.StatusNotFound, "about:blank")
}
