//go:build integration

package http_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

func amountOf(m money) string { return string(m.Amount) }

// Booked cash Transactions count in their Transaction-date month, a
// sub-Category under its root; a reversal cancels its original; a Transfer
// leg never counts; Uncategorised and other currencies are only noted
// (budgets spec "Actuals").
func TestActualsComeFromBookedTransactions(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	food := f.category(t, "Food", "EXPENSE", "")
	groceries := f.category(t, "Groceries", "", food)
	gifts := f.category(t, "Gifts", "INCOME", "")
	purse := f.addWallet(t, "Purse", "EUR")
	dollars := f.addWallet(t, "Dollars", "USD")

	f.cash(t, f.wallet, "2026-01-20", eur("-10.00"), groceries)
	f.cash(t, f.wallet, "2026-01-21", eur("-2.50"), food)
	f.cash(t, f.wallet, "2026-01-22", eur("-3.00"), "")
	reversed := f.cash(t, f.wallet, "2026-01-23", eur("-4.00"), groceries)
	f.app.Post(t, f.path("/transactions/"+reversed+"/reverse"), f.token, nil).AssertStatus(t, http.StatusCreated)
	f.app.Post(t, f.path("/accounts/"+f.wallet+"/transactions"), f.token, map[string]any{
		"date": "2026-01-24", "amount": eur("-15.00"), "description": "To the purse", "counterpart_account_id": purse,
	}).AssertStatus(t, http.StatusCreated)
	f.cash(t, dollars, "2026-01-25", map[string]any{"amount": json.Number("-7.00"), "currency": "USD"}, food)
	f.cash(t, f.wallet, "2026-02-01", eur("50.00"), gifts)

	jan := f.month(t, "2026-01")

	if jan.Month != "2026-01" || jan.Currency != "EUR" || len(jan.Income.Categories) != 0 ||
		len(jan.Expense.Categories) != 1 {
		t.Fatalf("January = %+v, want Food alone: no Budget anywhere, and the Transfer never counts", jan)
	}

	r := jan.Expense.root(t, "Food")
	if amountOf(r.Actual) != "12.50" || r.Period != nil || r.Planned != nil || r.Remaining != nil || r.Overridden ||
		len(r.Children) != 1 || r.Children[0].CategoryID != groceries || amountOf(r.Children[0].Actual) != "10.00" ||
		len(r.Children[0].Children) != 0 {
		t.Errorf("Food = %+v, want 12.50 with Groceries 10.00 under it (the reversal cancels its original)", r)
	}

	if amountOf(jan.Expense.ActualTotal) != "12.50" || amountOf(jan.Expense.PlannedTotal) != "0.00" ||
		amountOf(jan.ActualNet) != "-12.50" || amountOf(jan.PlannedNet) != "0.00" {
		t.Errorf("January totals = %+v, nets %+v / %+v", jan.Expense, jan.PlannedNet, jan.ActualNet)
	}

	if amountOf(jan.Uncategorised.MoneyIn) != "0.00" || amountOf(jan.Uncategorised.MoneyOut) != "3.00" {
		t.Errorf("uncategorised = %+v, want 3.00 out", jan.Uncategorised)
	}

	if len(jan.NotConverted) != 1 || jan.NotConverted[0].Currency != "USD" ||
		amountOf(jan.NotConverted[0].MoneyOut) != "7.00" || jan.NotConverted[0].MoneyOut.Currency != "USD" ||
		amountOf(jan.NotConverted[0].MoneyIn) != "0.00" {
		t.Errorf("not converted = %+v, want USD 7.00 out", jan.NotConverted)
	}

	feb := f.month(t, "2026-02")
	if len(feb.Expense.Categories) != 0 || len(feb.Income.Categories) != 1 ||
		amountOf(feb.Income.root(t, "Gifts").Actual) != "50.00" || amountOf(feb.ActualNet) != "50.00" ||
		amountOf(feb.Uncategorised.MoneyOut) != "0.00" || len(feb.NotConverted) != 0 {
		t.Errorf("February = %+v, want the Gifts income alone", feb)
	}
}

// Changing a Transaction's Category moves its actual between roots, and
// moving a Category shows its past actuals under its new root (budgets spec
// Q11).
func TestRecategorisingAndMovingCategoriesMoveActuals(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	food := f.category(t, "Food", "EXPENSE", "")
	car := f.category(t, "Car", "EXPENSE", "")
	groceries := f.category(t, "Groceries", "EXPENSE", "")

	paid := f.cash(t, f.wallet, "2026-01-10", eur("-20.00"), food)
	f.cash(t, f.wallet, "2026-01-11", eur("-30.00"), groceries)

	f.app.Patch(t, f.path("/transactions/"+paid), f.token, map[string]any{"category_id": car}).
		AssertStatus(t, http.StatusOK)

	jan := f.month(t, "2026-01")
	if jan.Expense.has("Food") || amountOf(jan.Expense.root(t, "Car").Actual) != "20.00" ||
		amountOf(jan.Expense.root(t, "Groceries").Actual) != "30.00" {
		t.Errorf("after the recategorisation = %+v, want Car 20.00 and Groceries 30.00, no Food", jan.Expense)
	}

	f.app.Patch(t, f.path("/categories/"+groceries), f.token, map[string]any{"parent_id": food}).
		AssertStatus(t, http.StatusOK)

	jan = f.month(t, "2026-01")

	r := jan.Expense.root(t, "Food")
	if jan.Expense.has("Groceries") || amountOf(r.Actual) != "30.00" || len(r.Children) != 1 ||
		r.Children[0].Name != "Groceries" {
		t.Errorf("after the move = %+v, want Groceries' January under Food", jan.Expense)
	}
}

// An Accept counts in its row's month, Uncategorised until a Rule applies a
// Category to it.
func TestAcceptedRowsAndRuleAppliesCount(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	salary := f.category(t, "Salary", "INCOME", "")
	housing := f.category(t, "Housing", "EXPENSE", "")
	pending := f.importStatement(t)

	f.accept(t, pending["Salary"], salary)
	f.accept(t, pending["Rent"], "")

	jan := f.month(t, "2026-01")
	if amountOf(jan.Income.root(t, "Salary").Actual) != "3000.00" || len(jan.Expense.Categories) != 0 ||
		amountOf(jan.Uncategorised.MoneyOut) != "1000.00" {
		t.Fatalf("January = %+v, want Salary 3000.00 and the Rent Uncategorised (the Opening balance never counts)", jan)
	}

	f.app.Post(t, f.path("/rules"), f.token, map[string]any{
		"name": "Rent", "enabled": true, "category_id": housing,
		"conditions":          map[string]any{"description": map[string]any{"operator": "CONTAINS", "value": "rent"}},
		"apply_retroactively": true, "expected_count": 1,
	}).AssertStatus(t, http.StatusCreated)

	jan = f.month(t, "2026-01")
	if amountOf(jan.Expense.root(t, "Housing").Actual) != "1000.00" || amountOf(jan.Uncategorised.MoneyOut) != "0.00" ||
		amountOf(jan.ActualNet) != "2000.00" {
		t.Errorf("after the Rule = %+v, want Housing 1000.00 and nothing Uncategorised", jan)
	}

	// The Budget fold and the actuals both survive a rebuild of the folds.
	f.changed(t, housing, monthly("2026-01", "1200.00"))
	f.app.Rebuild(t)

	r := f.month(t, "2026-01").Expense.root(t, "Housing")
	if r.Planned == nil || amountOf(*r.Planned) != "1200.00" || amountOf(*r.Remaining) != "200.00" {
		t.Errorf("after a rebuild Housing = %+v, want 1200.00 planned, 200.00 remaining", r)
	}
}
