package app

import (
	"testing"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

func dec(s string) sharedkernel.Decimal {
	d, err := sharedkernel.ParseDecimal(s)
	if err != nil {
		panic(err)
	}

	return d
}

func sum(category uuid.UUID, currency, net string) ActualSum {
	n := dec(net)
	s := ActualSum{CategoryID: category, Currency: currency, Net: n, Active: !n.IsZero()}

	if n.IsPositive() {
		s.MoneyIn = n
	} else {
		s.MoneyOut = n
	}

	return s
}

// Actuals roll up to each root under the tree as it stands now; roots with
// neither a Budget nor activity are left out; Internal Categories never
// count; other currencies are noted, not counted.
func TestTheMonthViewRollsActualsUpToTheirRoots(t *testing.T) {
	t.Parallel()

	var (
		food, groceries, eatingOut, coffee = uuid.New(), uuid.New(), uuid.New(), uuid.New()
		salary, gifts, car, transfer       = uuid.New(), uuid.New(), uuid.New(), uuid.New()
		uncategorised                      = uuid.New()
	)

	eur, _ := sharedkernel.ParseCurrency("EUR")
	jan := domain.NewMonth(2027, 1)

	categories := []Category{
		{ID: food, Name: "Food", Kind: CategoryExpense},
		{ID: groceries, ParentID: food, Name: "groceries", Kind: CategoryExpense},
		{ID: eatingOut, ParentID: food, Name: "Eating out", Kind: CategoryExpense},
		{ID: coffee, ParentID: eatingOut, Name: "Coffee", Kind: CategoryExpense},
		{ID: salary, Name: "Salary", Kind: CategoryIncome},
		{ID: gifts, Name: "Gifts", Kind: CategoryIncome},
		{ID: car, Name: "Car", Kind: CategoryExpense},
		{ID: transfer, Name: "Account transfer", Kind: CategoryInternal},
		{ID: uncategorised, Name: "Uncategorised", Kind: CategoryInternal, InternalRole: RoleUncategorised},
	}

	foodPlan, _ := domain.Plan{}.With(domain.Change{From: domain.NewMonth(2026, 6), Period: domain.Monthly, Amount: new(dec("1000"))})
	carPlan, _ := domain.Plan{}.With(domain.Change{From: jan, Period: domain.Monthly, Amount: new(dec("200"))})
	salaryPlan, _ := domain.Plan{}.With(domain.Change{From: jan, Period: domain.Monthly, Amount: new(dec("3000"))})

	view := monthView(jan, eur, categories, []Budget{
		{CategoryID: food, Plan: foodPlan}, {CategoryID: car, Plan: carPlan}, {CategoryID: salary, Plan: salaryPlan},
	}, []ActualSum{
		sum(groceries, "EUR", "-300"),
		sum(coffee, "EUR", "-20"),
		sum(food, "EUR", "-5"),
		sum(salary, "EUR", "3100"),
		sum(transfer, "EUR", "-500"),
		{CategoryID: uncategorised, Currency: "EUR", Net: dec("-30"), MoneyIn: dec("10"), MoneyOut: dec("-40"), Active: true},
		sum(groceries, "USD", "-12"),
		sum(gifts, "EUR", "0"),
	})

	if len(view.Expense.Categories) != 2 || view.Expense.Categories[0].Name != "Car" || view.Expense.Categories[1].Name != "Food" {
		t.Fatalf("expense roots = %+v, want Car (budgeted, no activity) then Food", view.Expense.Categories)
	}

	f := view.Expense.Categories[1]
	if !f.Actual.Equal(dec("325")) || !f.Planned.Equal(dec("1000")) || !f.Remaining.Equal(dec("675")) || f.Period != domain.Monthly {
		t.Errorf("Food = %+v, want 325 of 1000 monthly, 675 remaining", f)
	}

	if len(f.Children) != 2 || f.Children[0].Name != "Eating out" || !f.Children[0].Actual.Equal(dec("20")) ||
		len(f.Children[0].Children) != 1 || f.Children[1].Name != "groceries" || !f.Children[1].Actual.Equal(dec("300")) {
		t.Errorf("Food's children = %+v, want Eating out 20 (Coffee under it) and groceries 300, by name", f.Children)
	}

	if len(view.Income.Categories) != 1 || view.Income.Categories[0].Name != "Salary" {
		t.Errorf("income roots = %+v, want Salary only: Gifts netted to nothing and has no Budget", view.Income.Categories)
	}

	if !view.Expense.PlannedTotal.Equal(dec("1200")) || !view.Expense.ActualTotal.Equal(dec("325")) ||
		!view.Income.PlannedTotal.Equal(dec("3000")) || !view.Income.ActualTotal.Equal(dec("3100")) {
		t.Errorf("totals = %+v / %+v", view.Income, view.Expense)
	}

	if !view.PlannedNet.Equal(dec("1800")) || !view.ActualNet.Equal(dec("2775")) {
		t.Errorf("nets = %s planned, %s actual; want 1800 and 2775", view.PlannedNet, view.ActualNet)
	}

	if !view.Uncategorised.MoneyIn.Equal(dec("10")) || !view.Uncategorised.MoneyOut.Equal(dec("40")) {
		t.Errorf("uncategorised = %+v, want 10 in, 40 out", view.Uncategorised)
	}

	if len(view.NotConverted) != 1 || view.NotConverted[0].Currency != "USD" ||
		!view.NotConverted[0].MoneyOut.Equal(dec("12")) || !view.NotConverted[0].MoneyIn.IsZero() {
		t.Errorf("not converted = %+v, want USD 12 out", view.NotConverted)
	}
}

func TestBudgetsArePagedByCategoryName(t *testing.T) {
	t.Parallel()

	a, b, c := uuid.New(), uuid.New(), uuid.New()
	categories := []Category{{ID: a, Name: "beta"}, {ID: b, Name: "Alpha"}, {ID: c, Name: "Gamma"}}
	budgets := []Budget{{CategoryID: a}, {CategoryID: b}, {CategoryID: c}}

	first := budgetPage(budgets, categories, nil, 2)
	if len(first.Items) != 2 || first.Items[0].CategoryID != b || first.Items[1].CategoryID != a || first.Next == nil {
		t.Fatalf("first page = %+v, want Alpha, beta and a cursor", first)
	}

	cursor, err := ParseBudgetCursor(first.Next.String())
	if err != nil {
		t.Fatal(err)
	}

	second := budgetPage(budgets, categories, &cursor, 2)
	if len(second.Items) != 1 || second.Items[0].CategoryID != c || second.Next != nil {
		t.Errorf("second page = %+v, want Gamma alone", second)
	}

	if _, err := ParseBudgetCursor("not a cursor"); err == nil {
		t.Error("ParseBudgetCursor accepted a cursor it didn't write")
	}
}
