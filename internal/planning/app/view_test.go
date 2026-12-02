package app

import (
	"testing"
	"time"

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

// A yearly root shows its actual and period in a month, but no plan, and
// stays out of the nets; the year view adds up monthly and yearly roots
// alike (budgets spec "Views").
func TestYearlyRootsInTheMonthAndYearViews(t *testing.T) {
	t.Parallel()

	food, insurance, salary := uuid.New(), uuid.New(), uuid.New()

	eur, _ := sharedkernel.ParseCurrency("EUR")
	jan := domain.NewMonth(2027, 1)

	categories := []Category{
		{ID: food, Name: "Food", Kind: CategoryExpense},
		{ID: insurance, Name: "Insurance", Kind: CategoryExpense},
		{ID: salary, Name: "Salary", Kind: CategoryIncome},
	}

	foodPlan, _ := domain.Plan{}.With(domain.Change{From: jan, Period: domain.Monthly, Amount: new(dec("100"))})
	foodPlan, _ = foodPlan.With(domain.Change{From: domain.NewMonth(2027, 7), Period: domain.Monthly, Amount: new(dec("110"))})
	insurancePlan, _ := domain.Plan{}.With(domain.Change{From: jan, Period: domain.Yearly, Amount: new(dec("1200"))})
	salaryPlan, _ := domain.Plan{}.With(domain.Change{From: jan, Period: domain.Monthly, Amount: new(dec("3000"))})

	budgets := []Budget{
		{CategoryID: food, Plan: foodPlan}, {CategoryID: insurance, Plan: insurancePlan}, {CategoryID: salary, Plan: salaryPlan},
	}
	sums := []ActualSum{sum(food, "EUR", "-90"), sum(insurance, "EUR", "-1150"), sum(salary, "EUR", "3000")}

	month := monthView(jan, eur, categories, budgets, sums)

	ins := month.Expense.Categories[1]
	if ins.Name != "Insurance" || ins.Period != domain.Yearly || ins.Planned != nil || ins.Remaining != nil ||
		!ins.Actual.Equal(dec("1150")) {
		t.Errorf("Insurance in the month = %+v, want YEARLY with its 1150 actual and no plan", ins)
	}

	if !month.Expense.PlannedTotal.Equal(dec("100")) || !month.PlannedNet.Equal(dec("2900")) ||
		!month.ActualNet.Equal(dec("2910")) {
		t.Errorf("month: expense planned %s, nets %s / %s; want 100, 2900 and 2910 (Insurance left out)",
			month.Expense.PlannedTotal, month.PlannedNet, month.ActualNet)
	}

	year := yearView(2027, eur, categories, budgets, sums)

	f, ins := year.Expense.Categories[0], year.Expense.Categories[1]
	if f.Period != domain.Monthly || !f.Planned.Equal(dec("1260")) || !f.Remaining.Equal(dec("1170")) {
		t.Errorf("Food in the year = %+v, want 1260 planned (6 × 100 + 6 × 110), 1170 remaining", f)
	}

	if ins.Period != domain.Yearly || !ins.Planned.Equal(dec("1200")) || !ins.Remaining.Equal(dec("50")) {
		t.Errorf("Insurance in the year = %+v, want 1200 planned, 50 remaining", ins)
	}

	if !year.Expense.PlannedTotal.Equal(dec("2460")) || !year.Income.PlannedTotal.Equal(dec("36000")) ||
		!year.PlannedNet.Equal(dec("33540")) || !year.ActualNet.Equal(dec("1760")) {
		t.Errorf("year: expense planned %s, income planned %s, nets %s / %s; want 2460, 36000, 33540 and 1760",
			year.Expense.PlannedTotal, year.Income.PlannedTotal, year.PlannedNet, year.ActualNet)
	}

	if empty := yearView(2026, eur, categories, budgets, nil); len(empty.Expense.Categories) != 0 ||
		len(empty.Income.Categories) != 0 {
		t.Errorf("2026 = %+v, want no roots: no Budget and no activity", empty.View)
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

// A month whose plan is an override is marked overridden, and so is a
// year with such a month; the year adds the override up with the rest.
func TestOverriddenRootsInTheMonthAndYearViews(t *testing.T) {
	t.Parallel()

	food := uuid.New()
	eur, _ := sharedkernel.ParseCurrency("EUR")
	categories := []Category{{ID: food, Name: "Food", Kind: CategoryExpense}}

	amount := dec("100")
	plan, _ := domain.Plan{}.With(domain.Change{From: domain.NewMonth(2027, 1), Period: domain.Monthly, Amount: &amount})
	plan, _ = plan.WithOverride(domain.Override{Month: domain.NewMonth(2027, 12), Amount: dec("250")})
	budgets := []Budget{{CategoryID: food, Plan: plan}}

	for m, want := range map[int]struct {
		planned    string
		overridden bool
	}{11: {"100", false}, 12: {"250", true}} {
		r := monthView(domain.NewMonth(2027, time.Month(m)), eur, categories, budgets, nil).Expense.Categories[0]
		if r.Overridden != want.overridden || !r.Planned.Equal(dec(want.planned)) {
			t.Errorf("2027-%02d: planned %s, overridden %v; want %s, %v", m, r.Planned, r.Overridden,
				want.planned, want.overridden)
		}
	}

	y := yearView(2027, eur, categories, budgets, nil).Expense.Categories[0]
	if !y.Overridden || !y.Planned.Equal(dec("1350")) {
		t.Errorf("2027: planned %s, overridden %v; want 1350 (11 × 100 + 250), true", y.Planned, y.Overridden)
	}

	if y := yearView(2028, eur, categories, budgets, nil).Expense.Categories[0]; y.Overridden {
		t.Error("2028: overridden, want not")
	}
}
