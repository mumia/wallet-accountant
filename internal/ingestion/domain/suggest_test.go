package domain_test

import (
	"slices"
	"testing"

	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

var (
	bakery  = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000040")
	thirdID = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000041")
)

// fakeLookups answers learned and similar lookups from maps, and records
// what it was asked.
type fakeLookups struct {
	learned map[domain.LearnedKey]sharedkernel.ID
	similar map[domain.LearnedKey][]sharedkernel.ID
	asked   []domain.LearnedKey
}

func (f *fakeLookups) Learned(k domain.LearnedKey) (sharedkernel.ID, bool) {
	f.asked = append(f.asked, k)
	c, ok := f.learned[k]

	return c, ok
}

func (f *fakeLookups) Similar(k domain.LearnedKey) []sharedkernel.ID {
	f.asked = append(f.asked, k)

	return f.similar[k]
}

func shopRule(id, category sharedkernel.ID, kind domain.CategoryKind, name string) domain.SuggestingRule {
	return domain.SuggestingRule{
		ID: id, CategoryID: category, CategoryKind: kind, CategoryName: name,
		Conditions: domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona")},
	}
}

func assertSuggestions(t *testing.T, name string, got []domain.CategorySuggestion, want ...domain.CategorySuggestion) {
	t.Helper()

	if got == nil {
		t.Errorf("%s: suggestions are nil, want a list", name)
	}

	if !slices.EqualFunc(got, want, func(a, b domain.CategorySuggestion) bool {
		return a.CategoryID == b.CategoryID && a.Source == b.Source && slices.Equal(a.RuleIDs, b.RuleIDs)
	}) {
		t.Errorf("%s: suggestions = %+v, want %+v", name, got, want)
	}
}

// The suggestion steps run in order, each only when the ones before found
// nothing (rules-and-suggestions spec "Solution").
func TestSuggestionOrder(t *testing.T) {
	t.Parallel()

	shop := ruleRow("MERCADONA", "COMPRA", "-40.00")
	key, _ := domain.LearnedKeyOf(shop)
	lookups := func() *fakeLookups {
		return &fakeLookups{
			learned: map[domain.LearnedKey]sharedkernel.ID{key: household},
			similar: map[domain.LearnedKey][]sharedkernel.ID{key: {bakery}},
		}
	}

	l := lookups()
	assertSuggestions(t, "a matching Rule hides learned and similar",
		domain.Suggest(shop, []domain.SuggestingRule{shopRule(aRule, groceries, domain.CategoryExpense, "Groceries")}, l),
		domain.CategorySuggestion{CategoryID: groceries, Source: domain.SuggestedByRule, RuleIDs: []sharedkernel.ID{aRule}})

	if len(l.asked) != 0 {
		t.Errorf("a Rule matched, yet the lookups were asked for %v", l.asked)
	}

	assertSuggestions(t, "learned", domain.Suggest(shop, nil, lookups()),
		domain.CategorySuggestion{CategoryID: household, Source: domain.SuggestedLearned})

	l = lookups()
	delete(l.learned, key)
	assertSuggestions(t, "similar", domain.Suggest(shop, nil, l),
		domain.CategorySuggestion{CategoryID: bakery, Source: domain.SuggestedAsSimilar})

	assertSuggestions(t, "nothing", domain.Suggest(shop, nil, &fakeLookups{}))

	assertSuggestions(t, "nothing to learn from", domain.Suggest(ruleRow("", "1234", "-1"), nil, &fakeLookups{}))
}

// Rules agreeing on a Category give one suggestion naming them all; Rules
// with different Categories are a conflict, ordered by Category name.
func TestRuleConflicts(t *testing.T) {
	t.Parallel()

	shop := ruleRow("MERCADONA", "COMPRA", "-40.00")
	rules := []domain.SuggestingRule{
		shopRule(otherRule, groceries, domain.CategoryExpense, "Groceries"),
		shopRule(thirdID, household, domain.CategoryExpense, "Ásia market"),
		shopRule(aRule, groceries, domain.CategoryExpense, "Groceries"),
	}

	assertSuggestions(t, "conflict", domain.Suggest(shop, rules, &fakeLookups{}),
		domain.CategorySuggestion{CategoryID: household, Source: domain.SuggestedByRule, RuleIDs: []sharedkernel.ID{thirdID}},
		domain.CategorySuggestion{
			CategoryID: groceries, Source: domain.SuggestedByRule, RuleIDs: []sharedkernel.ID{aRule, otherRule},
		})
}

// A Rule whose Category doesn't fit the row's direction is skipped, and
// learned suggestions apply instead; a Rule that doesn't match gives
// nothing.
func TestRulesThatDontFitOrMatch(t *testing.T) {
	t.Parallel()

	refund := ruleRow("MERCADONA", "DEVOLUCION", "5.00")
	key, _ := domain.LearnedKeyOf(refund)
	lookups := &fakeLookups{learned: map[domain.LearnedKey]sharedkernel.ID{key: salary}}

	assertSuggestions(t, "an Expense Rule on a refund",
		domain.Suggest(refund, []domain.SuggestingRule{shopRule(aRule, groceries, domain.CategoryExpense, "Groceries")}, lookups),
		domain.CategorySuggestion{CategoryID: salary, Source: domain.SuggestedLearned})

	other := shopRule(aRule, groceries, domain.CategoryExpense, "Groceries")
	other.Conditions.Party = text(domain.OperatorEquals, "lidl")

	assertSuggestions(t, "no match", domain.Suggest(ruleRow("MERCADONA", "x", "-1"), []domain.SuggestingRule{other}, &fakeLookups{}))

	zero := ruleRow("MERCADONA", "x", "0")
	assertSuggestions(t, "a zero amount takes either kind",
		domain.Suggest(zero, []domain.SuggestingRule{shopRule(aRule, salary, domain.CategoryIncome, "Salary")}, &fakeLookups{}),
		domain.CategorySuggestion{CategoryID: salary, Source: domain.SuggestedByRule, RuleIDs: []sharedkernel.ID{aRule}})
}
