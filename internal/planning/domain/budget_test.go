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

func yearlyFrom(from, value string) domain.ChangeBudget {
	c := changeTo(from, value)
	c.Period = domain.Yearly

	return c
}

func changedYearly(from, value string) domain.BudgetEvent {
	return domain.BudgetChanged{CategoryID: food, From: month(from), Period: domain.Yearly, Amount: amount(value)}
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

func TestSettingAYearlyBudget(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Budget).When(yearlyFrom("2027-01", "1200")).Then(changedYearly("2027-01", "1200"))
}

// A Category switches period only from a January, and both ways
// (budgets spec "Periods and plans").
func TestSwitchingPeriodFromAJanuary(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Budget, changed("2026-03", "100")).
		When(yearlyFrom("2027-01", "1500")).
		Then(changedYearly("2027-01", "1500"))

	decidertest.Given(t, domain.Budget, changed("2026-03", "100"), changedYearly("2027-01", "1500")).
		When(changeTo("2028-01", "90")).
		Then(changed("2028-01", "90"))

	// A yearly amount changes from a January too.
	decidertest.Given(t, domain.Budget, changedYearly("2027-01", "1500")).
		When(yearlyFrom("2029-01", "1600")).
		Then(changedYearly("2029-01", "1600"))

	// A monthly Budget starts in any month after a yearly one was ended.
	endYearly := endFrom("2028-01")
	endYearly.Period = domain.Yearly

	decidertest.Given(t, domain.Budget, changedYearly("2027-01", "1500")).
		When(endYearly).
		Then(domain.BudgetChanged{CategoryID: food, From: month("2028-01"), Period: domain.Yearly})

	decidertest.Given(t, domain.Budget, changedYearly("2027-01", "1500"),
		domain.BudgetEvent(domain.BudgetChanged{CategoryID: food, From: month("2028-01"), Period: domain.Yearly})).
		When(changeTo("2028-05", "90")).
		Then(changed("2028-05", "90"))
}

func TestAChangeOutsideAJanuaryIsRefused(t *testing.T) {
	t.Parallel()

	endYearly := endFrom("2027-06")
	endYearly.Period = domain.Yearly

	for name, tc := range map[string]struct {
		given []domain.BudgetEvent
		cmd   domain.ChangeBudget
	}{
		"yearly from a March":           {nil, yearlyFrom("2027-03", "1200")},
		"to yearly from a March":        {[]domain.BudgetEvent{changed("2027-01", "100")}, yearlyFrom("2027-03", "1200")},
		"to monthly from a March":       {[]domain.BudgetEvent{changedYearly("2027-01", "1200")}, changeTo("2028-03", "100")},
		"a yearly end from a June":      {[]domain.BudgetEvent{changedYearly("2027-01", "1200")}, endYearly},
		"a monthly end of a yearly one": {[]domain.BudgetEvent{changedYearly("2027-01", "1200")}, endFrom("2027-06")},
		"leaving a later monthly change switching period": {
			[]domain.BudgetEvent{changed("2027-01", "100"), changed("2027-07", "120")},
			yearlyFrom("2027-01", "1200"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := decidertest.Given(t, domain.Budget, tc.given...).State()

			_, err := domain.Budget.Decide(s, tc.cmd)
			if got, ok := errors.AsType[*domain.InvalidBudgetError](err); !ok || got.Reason != domain.BudgetNotFromJanuary {
				t.Errorf("error = %v, want reason NOT_FROM_JANUARY", err)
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
