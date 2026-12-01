package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

var (
	checking = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000030")
	savings  = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000031")
	salary   = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000032")
)

func text(op domain.TextOperator, value string) *domain.TextCondition {
	return &domain.TextCondition{Operator: op, Value: value}
}

func ruleRow(party, description, amount string) domain.ImportedTransactionState {
	return domain.ImportedTransactionState{
		AccountID: checking, Party: party, Description: description, Amount: dec(amount),
	}
}

// A Rule matches a row when every condition it has holds; text is compared
// normalised (rules-and-suggestions spec "Matching").
func TestRuleMatching(t *testing.T) {
	t.Parallel()

	shop := ruleRow("Mercadona SA", "COMPRA 4532 MERCADONA", "-40.00")
	fee := ruleRow("", "Maintenance fee", "-2.00")
	refund := ruleRow("MERCADONA", "Devolución", "5.00")
	zero := ruleRow("Café Lua", "Adjustment", "0")

	for _, c := range []struct {
		name       string
		conditions domain.RuleConditions
		row        domain.ImportedTransactionState
		want       bool
	}{
		{"party equals, normalised", domain.RuleConditions{Party: text(domain.OperatorEquals, " mercadona  sa ")}, shop, true},
		{"party equals is whole", domain.RuleConditions{Party: text(domain.OperatorEquals, "mercadona")}, shop, false},
		{"party contains", domain.RuleConditions{Party: text(domain.OperatorContains, "CADO")}, shop, true},
		{"party contains, missing", domain.RuleConditions{Party: text(domain.OperatorContains, "lidl")}, shop, false},
		{"party starts with", domain.RuleConditions{Party: text(domain.OperatorStartsWith, "merca")}, shop, true},
		{"party starts with, not at the start", domain.RuleConditions{Party: text(domain.OperatorStartsWith, "sa")}, shop, false},
		{"accents ignored", domain.RuleConditions{Party: text(domain.OperatorEquals, "CAFE LUA")}, zero, true},
		{"description accents ignored", domain.RuleConditions{Description: text(domain.OperatorStartsWith, "devolucion")}, refund, true},
		{"a row with no Party fails a party condition", domain.RuleConditions{Party: text(domain.OperatorContains, "m")}, fee, false},
		{"description alone", domain.RuleConditions{Description: text(domain.OperatorContains, "fee")}, fee, true},
		{"both must hold", domain.RuleConditions{
			Party: text(domain.OperatorContains, "mercadona"), Description: text(domain.OperatorContains, "compra"),
		}, shop, true},
		{"both must hold, one fails", domain.RuleConditions{
			Party: text(domain.OperatorContains, "mercadona"), Description: text(domain.OperatorContains, "devol"),
		}, shop, false},
		{"account", domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona"), AccountID: checking}, shop, true},
		{"another account", domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona"), AccountID: savings}, shop, false},
		{"direction out", domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona"), Direction: domain.DirectionOut}, shop, true},
		{"direction in on money out", domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona"), Direction: domain.DirectionIn}, shop, false},
		{"direction in", domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona"), Direction: domain.DirectionIn}, refund, true},
		{"zero counts as out", domain.RuleConditions{Party: text(domain.OperatorContains, "lua"), Direction: domain.DirectionOut}, zero, true},
		{"zero isn't in", domain.RuleConditions{Party: text(domain.OperatorContains, "lua"), Direction: domain.DirectionIn}, zero, false},
	} {
		if got := c.conditions.Matches(c.row); got != c.want {
			t.Errorf("%s: Matches = %t, want %t", c.name, got, c.want)
		}
	}
}

// An Expense Category never fits money in, an Income one never money out,
// and a zero amount takes either (ADR-0004).
func TestCategoryFit(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		kind   domain.CategoryKind
		amount string
		want   bool
	}{
		{domain.CategoryExpense, "-1", true},
		{domain.CategoryExpense, "1", false},
		{domain.CategoryExpense, "0", true},
		{domain.CategoryIncome, "1", true},
		{domain.CategoryIncome, "-1", false},
		{domain.CategoryIncome, "0", true},
	} {
		if got := domain.Fits(c.kind, dec(c.amount)); got != c.want {
			t.Errorf("Fits(%s, %s) = %t, want %t", c.kind, c.amount, got, c.want)
		}
	}
}

var (
	groceriesExpense = domain.RuleCategory{ID: groceries, Kind: domain.CategoryExpense}
	salaryIncome     = domain.RuleCategory{ID: salary, Kind: domain.CategoryIncome}
)

func mercadonaRule() domain.CreateRule {
	return domain.CreateRule{
		Name: "  Mercadona  ", Enabled: true, Category: groceriesExpense,
		Conditions: domain.RuleConditions{Party: text(domain.OperatorContains, " mercadona ")},
	}
}

func ruleCreated() domain.RuleEvent {
	return domain.RuleCreated{
		Name: "Mercadona", Enabled: true, CategoryID: groceries,
		Conditions: domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona")},
	}
}

// Creating a Rule records it with its name and text values trimmed.
func TestCreatingARule(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Rule).When(mercadonaRule()).Then(ruleCreated())

	decidertest.Given(t, domain.Rule, ruleCreated()).When(mercadonaRule()).ThenError(domain.ErrRuleAlreadyCreated)
}

// refusal is the reason the Rule Decider refuses cmd for, after past.
func refusal(t *testing.T, cmd domain.RuleCommand, past ...domain.RuleEvent) domain.RuleRefusal {
	t.Helper()

	s := decidertest.Given(t, domain.Rule, past...).State()

	_, err := domain.Rule.Decide(s, cmd)

	invalid, ok := errors.AsType[*domain.InvalidRuleError](err)
	if !ok {
		t.Fatalf("Decide = %v, want an *InvalidRuleError", err)
	}

	if !errors.Is(err, domain.ErrInvalidRule) {
		t.Errorf("%v isn't ErrInvalidRule", err)
	}

	return invalid.Reason
}

// Every way a Rule's definition is refused, on create and on change
// (rules-and-suggestions spec "Rules").
func TestRuleValidation(t *testing.T) {
	t.Parallel()

	with := func(change func(*domain.CreateRule)) domain.CreateRule {
		c := mercadonaRule()
		change(&c)

		return c
	}

	for _, c := range []struct {
		name string
		cmd  domain.CreateRule
		want domain.RuleRefusal
	}{
		{"no text condition", with(func(c *domain.CreateRule) {
			c.Conditions = domain.RuleConditions{Direction: domain.DirectionOut}
		}), domain.RuleNoTextCondition},
		{"empty party", with(func(c *domain.CreateRule) {
			c.Conditions.Party = text(domain.OperatorEquals, " \t ")
		}), domain.RuleEmptyValue},
		{"empty description", with(func(c *domain.CreateRule) {
			c.Conditions.Description = text(domain.OperatorContains, "")
		}), domain.RuleEmptyValue},
		{"a combining accent alone is empty", with(func(c *domain.CreateRule) {
			c.Conditions.Party = text(domain.OperatorEquals, "́")
		}), domain.RuleEmptyValue},
		{"unknown operator", with(func(c *domain.CreateRule) {
			c.Conditions.Party = text("LIKE", "mercadona")
		}), domain.RuleUnknownOperator},
		{"unknown direction", with(func(c *domain.CreateRule) {
			c.Conditions.Direction = "SIDEWAYS"
		}), domain.RuleUnknownDirection},
		{"in with an Expense Category", with(func(c *domain.CreateRule) {
			c.Conditions.Direction = domain.DirectionIn
		}), domain.RuleDirectionCategoryKind},
		{"out with an Income Category", with(func(c *domain.CreateRule) {
			c.Conditions.Direction, c.Category = domain.DirectionOut, salaryIncome
		}), domain.RuleDirectionCategoryKind},
		{"unknown account", with(func(c *domain.CreateRule) {
			c.Conditions.AccountID = savings
		}), domain.RuleUnknownAccount},
		{"blank name", with(func(c *domain.CreateRule) { c.Name = "   " }), domain.RuleInvalidName},
		{"name too long", with(func(c *domain.CreateRule) { c.Name = strings.Repeat("é", 101) }), domain.RuleInvalidName},
	} {
		if got := refusal(t, c.cmd); got != c.want {
			t.Errorf("%s: refused for %s, want %s", c.name, got, c.want)
		}
	}

	decidertest.Given(t, domain.Rule).
		When(with(func(c *domain.CreateRule) { c.Category = domain.RuleCategory{} })).
		ThenError(domain.ErrRuleCategoryRequired)

	if got := refusal(t, domain.ChangeRule{
		Conditions: &domain.RuleConditions{Party: text(domain.OperatorEquals, "")}, Category: groceriesExpense,
	}, ruleCreated()); got != domain.RuleEmptyValue {
		t.Errorf("change: refused for %s, want %s", got, domain.RuleEmptyValue)
	}

	// The direction is checked against the Category the Rule ends up with.
	if got := refusal(t, domain.ChangeRule{Category: salaryIncome}, domain.RuleCreated{
		Name: "Mercadona", Enabled: true, CategoryID: groceries,
		Conditions: domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona"), Direction: domain.DirectionOut},
	}); got != domain.RuleDirectionCategoryKind {
		t.Errorf("change of Category: refused for %s, want %s", got, domain.RuleDirectionCategoryKind)
	}
}

// Valid edge cases: a name of exactly 100 characters, a known Account, a
// direction that fits, and a direction with an Income Category.
func TestValidRules(t *testing.T) {
	t.Parallel()

	c := mercadonaRule()
	c.Name = strings.Repeat("é", 100)
	c.Conditions.AccountID, c.AccountKnown = checking, true
	c.Conditions.Direction = domain.DirectionOut

	if _, err := domain.Rule.Decide(domain.Rule.Initial, c); err != nil {
		t.Errorf("Decide = %v, want it created", err)
	}

	c = mercadonaRule()
	c.Category, c.Conditions.Direction = salaryIncome, domain.DirectionIn

	if _, err := domain.Rule.Decide(domain.Rule.Initial, c); err != nil {
		t.Errorf("Decide = %v, want it created", err)
	}
}

// A change records the Rule as it ends up; one that changes nothing
// records nothing, and a deleted Rule can't be changed or deleted again.
func TestChangingAndDeletingARule(t *testing.T) {
	t.Parallel()

	off, name := false, " Supermarket "

	decidertest.Given(t, domain.Rule, ruleCreated()).
		When(domain.ChangeRule{Name: &name, Enabled: &off, Category: groceriesExpense}).
		Then(domain.RuleChanged{
			Name: "Supermarket", Enabled: false, CategoryID: groceries,
			Conditions: domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona")},
		})

	same := "Mercadona"
	decidertest.Given(t, domain.Rule, ruleCreated()).
		When(domain.ChangeRule{Name: &same, Category: groceriesExpense}).
		Then()

	decidertest.Given(t, domain.Rule, ruleCreated()).When(domain.DeleteRule{}).Then(domain.RuleDeleted{})

	decidertest.Given[domain.RuleState, domain.RuleCommand, domain.RuleEvent](t, domain.Rule, ruleCreated(), domain.RuleDeleted{}).
		When(domain.ChangeRule{Name: &name, Category: groceriesExpense}).
		ThenError(domain.ErrRuleNotCreated)

	decidertest.Given[domain.RuleState, domain.RuleCommand, domain.RuleEvent](t, domain.Rule, ruleCreated(), domain.RuleDeleted{}).
		When(domain.DeleteRule{}).
		ThenError(domain.ErrRuleNotCreated)

	decidertest.Given(t, domain.Rule).When(domain.DeleteRule{}).ThenError(domain.ErrRuleNotCreated)

	if s := decidertest.Given[domain.RuleState, domain.RuleCommand, domain.RuleEvent](t, domain.Rule, ruleCreated(), domain.RuleDeleted{}).State(); s.Live() || s.Name != "Mercadona" {
		t.Errorf("deleted state = %+v, want not live and keeping its definition", s)
	}
}
