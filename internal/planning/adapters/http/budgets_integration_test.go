//go:build integration

package http_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// A monthly Budget applies from a month on until a later change; ending it
// stops it; the month view shows the plan in force (budgets spec stories 1,
// 5, 6, 8, 9).
func TestSettingChangingAndEndingAMonthlyBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	food := f.category(t, "Food", "EXPENSE", "")
	salary := f.category(t, "Salary", "INCOME", "")

	set := f.changed(t, food, monthly("2026-01", "1000.00"))
	if set.Budget.CategoryID != food || len(set.Budget.Changes) != 1 || set.Budget.Changes[0].FromMonth != "2026-01" ||
		set.Budget.Changes[0].Period != "MONTHLY" || amountOf(*set.Budget.Changes[0].Amount) != "1000.00" ||
		len(set.Budget.Overrides) != 0 || len(set.DroppedOverrides) != 0 {
		t.Fatalf("changed = %+v, want 1000.00 a month from 2026-01", set)
	}

	f.changed(t, food, ending("2026-06"))
	f.changed(t, food, monthly("2026-03", "1100.00"))
	f.changed(t, salary, monthly("2026-01", "3000"))
	f.cash(t, f.wallet, "2026-03-02", eur("-40.00"), food)

	b := f.getBudget(t, food)
	if len(b.Changes) != 3 || b.Changes[1].FromMonth != "2026-03" || amountOf(*b.Changes[1].Amount) != "1100.00" ||
		b.Changes[2].FromMonth != "2026-06" || b.Changes[2].Amount != nil || b.Changes[2].Period != "MONTHLY" {
		t.Errorf("budget = %+v, want 1000.00 from 2026-01, 1100.00 from 2026-03 and an end from 2026-06", b)
	}

	for m, want := range map[string]string{"2026-02": "1000.00", "2026-03": "1100.00", "2026-05": "1100.00"} {
		v := f.month(t, m)
		r := v.Expense.root(t, "Food")

		if r.Period == nil || *r.Period != "MONTHLY" || r.Planned == nil || amountOf(*r.Planned) != want {
			t.Errorf("%s Food = %+v, want %s planned", m, r, want)
		}
	}

	mar := f.month(t, "2026-03")
	r := mar.Expense.root(t, "Food")

	if amountOf(r.Actual) != "40.00" || amountOf(*r.Remaining) != "1060.00" ||
		amountOf(mar.Expense.PlannedTotal) != "1100.00" || amountOf(mar.Income.PlannedTotal) != "3000.00" ||
		amountOf(mar.PlannedNet) != "1900.00" || amountOf(mar.ActualNet) != "-40.00" {
		t.Errorf("March = %+v", mar)
	}

	sal := mar.Income.root(t, "Salary")
	if amountOf(sal.Actual) != "0.00" || amountOf(*sal.Remaining) != "3000.00" || len(sal.Children) != 0 {
		t.Errorf("Salary = %+v, want its Budget shown with no activity", sal)
	}

	// From June there is no Budget, and no activity: Food is left out.
	if jun := f.month(t, "2026-06"); jun.Expense.has("Food") || !jun.Income.has("Salary") {
		t.Errorf("June = %+v, want no Food", jun)
	}

	// The same change again records nothing.
	before := f.app.EventCount(t)
	f.changed(t, food, monthly("2026-03", "1100"))
	f.changed(t, food, ending("2026-06"))

	if after := f.app.EventCount(t); after != before {
		t.Errorf("the same changes again recorded %d events", after-before)
	}
}

func TestListingBudgets(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t), "alice")
	food := f.category(t, "food", "EXPENSE", "")
	car := f.category(t, "Car", "EXPENSE", "")
	salary := f.category(t, "Salary", "INCOME", "")
	f.category(t, "Unplanned", "EXPENSE", "")

	f.changed(t, salary, monthly("2026-01", "3000"))
	f.changed(t, food, monthly("2026-01", "1000"))
	f.changed(t, car, ending("2026-01"))

	type page struct {
		Items      []budget `json:"items"`
		NextCursor string   `json:"next_cursor"`
	}

	var first, second page
	f.app.Get(t, f.path("/budgets?limit=2"), f.token).AssertJSON(t, http.StatusOK, &first)

	if len(first.Items) != 2 || first.Items[0].CategoryID != car || first.Items[1].CategoryID != food ||
		first.NextCursor == "" {
		t.Fatalf("first page = %+v, want Car and food, by name ignoring case", first)
	}

	f.app.Get(t, f.path("/budgets?limit=2&cursor="+first.NextCursor), f.token).AssertJSON(t, http.StatusOK, &second)

	if len(second.Items) != 1 || second.Items[0].CategoryID != salary || second.NextCursor != "" {
		t.Errorf("second page = %+v, want Salary alone", second)
	}

	f.app.Get(t, f.path("/budgets?cursor=nope"), f.token).AssertProblem(t, http.StatusBadRequest, "/problems/invalid-cursor")

	// A root with no Budget has an empty plan.
	if b := f.getBudget(t, f.category(t, "Gifts", "INCOME", "")); len(b.Changes) != 0 || len(b.Overrides) != 0 {
		t.Errorf("unbudgeted = %+v, want an empty plan", b)
	}
}

func TestChangingABudgetWithItsIdempotencyKeyChangesItOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t), "alice")
	food := f.category(t, "Food", "EXPENSE", "")
	path := f.path("/budgets/" + food + "/changes")

	var first, again budgetChanged
	f.app.PostWithKey(t, path, f.token, "k-1", monthly("2026-01", "1000")).AssertJSON(t, http.StatusOK, &first)
	f.changed(t, food, monthly("2026-01", "900"))
	f.app.PostWithKey(t, path, f.token, "k-1", monthly("2026-01", "1000")).AssertJSON(t, http.StatusOK, &again)

	if amountOf(*again.Budget.Changes[0].Amount) != "1000.00" {
		t.Errorf("replayed = %+v, want the stored response", again)
	}

	if b := f.getBudget(t, food); amountOf(*b.Changes[0].Amount) != "900.00" {
		t.Errorf("budget = %+v, want 900.00: the replay changed nothing", b)
	}
}

// Every invalid-budget reason, the Internal and foreign Categories, and an
// unknown period (budgets spec "Validation").
func TestABudgetChangeIsRefused(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newFixture(t, app, "alice")
	bob := newFixture(t, app, "bob")
	food := f.category(t, "Food", "EXPENSE", "")
	groceries := f.category(t, "Groceries", "", food)
	uncategorised := f.internal(t, "Uncategorised")
	bobs := bob.category(t, "Food", "EXPENSE", "")

	for name, tc := range map[string]struct {
		category string
		body     map[string]any
		reason   string
	}{
		"a sub-Category":        {groceries, monthly("2026-01", "100"), "NOT_A_ROOT_CATEGORY"},
		"a negative amount":     {food, monthly("2026-01", "-0.01"), "NEGATIVE_AMOUNT"},
		"another currency":      {food, map[string]any{"from_month": "2026-01", "period": "MONTHLY", "amount": map[string]any{"amount": 10, "currency": "USD"}}, "INVALID_AMOUNT"},
		"too many decimals":     {food, monthly("2026-01", "10.001"), "INVALID_AMOUNT"},
		"ending a sub-Category": {groceries, ending("2026-01"), "NOT_A_ROOT_CATEGORY"},
		"yearly from a March":   {food, yearly("2026-03", "1200"), "NOT_FROM_JANUARY"},
	} {
		t.Run(name, func(t *testing.T) {
			r := f.changeBudget(t, tc.category, tc.body)
			r.AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-budget")

			var p struct {
				Reason string `json:"reason"`
			}

			if err := json.Unmarshal(r.Body, &p); err != nil || p.Reason != tc.reason {
				t.Errorf("reason = %q, want %s; body: %s", p.Reason, tc.reason, r.Body)
			}
		})
	}

	f.changeBudget(t, uncategorised, monthly("2026-01", "1")).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/internal-category")
	f.changeBudget(t, bobs, monthly("2026-01", "1")).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-category")
	f.changeBudget(t, food, map[string]any{"from_month": "2026-01", "period": "WEEKLY", "amount": eur("1")}).
		AssertProblem(t, http.StatusBadRequest, "about:blank")
	f.changeBudget(t, food, map[string]any{"from_month": "2026-13", "period": "MONTHLY"}).
		AssertProblem(t, http.StatusBadRequest, "about:blank")

	if b := f.getBudget(t, food); len(b.Changes) != 0 {
		t.Errorf("budget = %+v, want nothing recorded", b)
	}
}

func TestAnotherHouseholdsBudgetsAreNotFound(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	alice := newFixture(t, app, "alice")
	bob := newFixture(t, app, "bob")
	food := alice.category(t, "Food", "EXPENSE", "")
	alice.changed(t, food, monthly("2026-01", "1000"))

	for _, path := range []string{"/budgets", "/budgets/" + food, "/budget-months/2026-01", "/budget-years/2026"} {
		app.Get(t, alice.path(path), bob.token).AssertProblem(t, http.StatusNotFound, "about:blank")
	}

	app.Post(t, alice.path("/budgets/"+food+"/changes"), bob.token, monthly("2026-01", "1")).
		AssertProblem(t, http.StatusNotFound, "about:blank")
	app.Get(t, bob.path("/budgets/"+food), bob.token).AssertProblem(t, http.StatusNotFound, "about:blank")

	var list struct {
		Items []budget `json:"items"`
	}

	app.Get(t, bob.path("/budgets"), bob.token).AssertJSON(t, http.StatusOK, &list)

	if len(list.Items) != 0 {
		t.Errorf("bob's budgets = %+v, want none", list.Items)
	}

	if v := bob.month(t, "2026-01"); len(v.Expense.Categories) != 0 {
		t.Errorf("bob's month = %+v, want nothing of alice's", v)
	}

	if v := bob.year(t, "2026"); len(v.Expense.Categories) != 0 {
		t.Errorf("bob's year = %+v, want nothing of alice's", v)
	}
}
