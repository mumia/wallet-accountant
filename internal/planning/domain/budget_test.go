package domain_test

import (
	"errors"
	"testing"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

func eur() sharedkernel.Currency {
	c, err := sharedkernel.ParseCurrency("EUR")
	if err != nil {
		panic(err)
	}

	return c
}

var food = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000f1")

func changeTo(from, value string) domain.ChangeBudget {
	return domain.ChangeBudget{
		CategoryID: food, From: month(from), Period: domain.Monthly, Amount: &domain.Money{Amount: *amount(value), Currency: "EUR"},
		Root: true, BaseCurrency: eur(),
	}
}

func endFrom(from string) domain.ChangeBudget {
	return domain.ChangeBudget{CategoryID: food, From: month(from), Period: domain.Monthly, Root: true, BaseCurrency: eur()}
}

func changed(from, value string) domain.BudgetEvent {
	return domain.BudgetChanged{CategoryID: food, From: month(from), Period: domain.Monthly, Amount: amount(value)}
}

func ended(from string) domain.BudgetEvent {
	return domain.BudgetChanged{CategoryID: food, From: month(from), Period: domain.Monthly}
}

func TestSettingAMonthlyBudget(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Budget).When(changeTo("2027-01", "1000.00")).Then(changed("2027-01", "1000.00"))
}

func TestChangingAndEndingABudget(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Budget, changed("2027-01", "1000")).
		When(changeTo("2027-04", "1100")).
		Then(changed("2027-04", "1100"))

	decidertest.Given(t, domain.Budget, changed("2027-01", "1000")).
		When(endFrom("2027-06")).
		Then(ended("2027-06"))

	// A past month is fine: Budgets are plans, not books.
	decidertest.Given(t, domain.Budget, changed("2027-01", "1000")).
		When(changeTo("2020-01", "900")).
		Then(changed("2020-01", "900"))
}

func TestTheSameChangeAgainRecordsNothing(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Budget, changed("2027-01", "1000"), ended("2027-06")).
		When(changeTo("2027-01", "1000.00")).
		Then()

	decidertest.Given(t, domain.Budget, changed("2027-01", "1000"), ended("2027-06")).
		When(endFrom("2027-06")).
		Then()
}

func TestTheFoldIsThePlan(t *testing.T) {
	t.Parallel()

	s := decidertest.Given(t, domain.Budget, changed("2027-01", "1000"), changed("2027-07", "1200"),
		changed("2027-04", "1100"), ended("2027-07")).State()

	if s.CategoryID != food {
		t.Errorf("fold Category = %s, want %s", s.CategoryID, food)
	}

	want := planOf(monthly("2027-01", "1000"), monthly("2027-04", "1100"), ending("2027-07"))
	if len(s.Plan.Changes) != len(want.Changes) {
		t.Fatalf("plan = %+v, want %+v", s.Plan, want)
	}

	for i, c := range s.Plan.Changes {
		w := want.Changes[i]
		if c.From != w.From || c.Period != w.Period || c.Ends() != w.Ends() || (!c.Ends() && !c.Amount.Equal(*w.Amount)) {
			t.Errorf("change %d = %+v, want %+v", i, c, w)
		}
	}
}

func TestABudgetChangeIsRefused(t *testing.T) {
	t.Parallel()

	refused := func(reason domain.BudgetRefusal) error { return &domain.InvalidBudgetError{Reason: reason} }

	sub := changeTo("2027-01", "10")
	sub.Root = false

	negative := changeTo("2027-01", "-0.01")

	otherCurrency := changeTo("2027-01", "10")
	otherCurrency.Amount.Currency = "USD"

	tooPrecise := changeTo("2027-01", "10.001")

	yearly := changeTo("2027-01", "1200")
	yearly.Period = domain.Yearly

	unknown := changeTo("2027-01", "10")
	unknown.Period = "WEEKLY"

	noMonth := changeTo("2027-01", "10")
	noMonth.From = domain.Month{}

	noCategory := changeTo("2027-01", "10")
	noCategory.CategoryID = sharedkernel.NilID

	subEnding := endFrom("2027-01")
	subEnding.Root = false

	for name, tc := range map[string]struct {
		cmd  domain.ChangeBudget
		want error
	}{
		"a sub-Category":               {sub, refused(domain.BudgetNotARootCategory)},
		"a sub-Category, even ending":  {subEnding, refused(domain.BudgetNotARootCategory)},
		"a negative amount":            {negative, refused(domain.BudgetNegativeAmount)},
		"another currency":             {otherCurrency, refused(domain.BudgetInvalidAmount)},
		"more than the decimal places": {tooPrecise, refused(domain.BudgetInvalidAmount)},
		"yearly, not yet":              {yearly, domain.ErrYearlyNotSupported},
		"an unknown period":            {unknown, domain.ErrUnknownPeriod},
		"no month":                     {noMonth, domain.ErrMonthRequired},
		"no Category":                  {noCategory, domain.ErrCategoryRequired},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			want, refusal := errors.AsType[*domain.InvalidBudgetError](tc.want)
			if !refusal {
				decidertest.Given(t, domain.Budget).When(tc.cmd).ThenError(tc.want)

				return
			}

			_, err := domain.Budget.Decide(domain.Budget.Initial, tc.cmd)
			if got, ok := errors.AsType[*domain.InvalidBudgetError](err); !ok || got.Reason != want.Reason {
				t.Errorf("error = %v, want reason %s", err, want.Reason)
			}
		})
	}
}

func TestABudgetBelongsToOneCategory(t *testing.T) {
	t.Parallel()

	other := changeTo("2027-02", "10")
	other.CategoryID = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000f2")

	decidertest.Given(t, domain.Budget, changed("2027-01", "1000")).When(other).ThenError(domain.ErrOtherCategory)
}
