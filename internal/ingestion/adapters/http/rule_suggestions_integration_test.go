//go:build integration

package http_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// assertRuleSuggestions checks that the row's only suggestions are RULE
// ones for these Categories, in this order, each naming exactly these
// Rules.
func assertRuleSuggestions(t *testing.T, r suggestedRow, want ...suggestion) {
	t.Helper()

	for n := range want {
		want[n].Source = "RULE"
	}

	assertSuggests(t, r, want...)

	if r.Suggestions == nil || len(*r.Suggestions) != len(want) {
		return
	}

	got := *r.Suggestions
	for n, w := range want {
		if !sameSet(got[n].RuleIDs, w.RuleIDs) {
			t.Errorf("%s: suggestion %d names Rules %v, want %v", r.Description, n, got[n].RuleIDs, w.RuleIDs)
		}
	}
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)

	return slices.Equal(a, b)
}

// A matching Rule suggests its Category and hides learned and similar
// suggestions; Accepting with it records RULE with the Rule
// (rules-and-suggestions stories 6, 9).
func TestAMatchingRuleSuggestsItsCategory(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	household := f.createCategory(t, "Household", "EXPENSE")

	f.accepted(t, shop1, map[string]any{"category_id": household})
	assertSuggests(t, f.rowsByDescription(t)[shop2], suggestion{CategoryID: household, Source: "LEARNED"})

	r := f.createRule(t, "Mercadona", groceries, partyContains("mercadona"))

	rows := f.rowsByDescription(t)
	assertRuleSuggestions(t, rows[shop2], suggestion{CategoryID: groceries, RuleIDs: []string{r.RuleID}})
	assertSuggests(t, rows[saving])
	assertSource(t, rows[shop1], "MANUAL")

	f.accepted(t, shop2, map[string]any{"category_id": groceries})

	got := f.rowsByDescription(t)[shop2]
	assertSource(t, got, "RULE")

	if got.Source == nil || !sameSet(got.Source.RuleIDs, []string{r.RuleID}) {
		t.Errorf("category_source = %+v, want RULE naming %s", got.Source, r.RuleID)
	}
}

// Rules suggesting different Categories are a conflict: every Category is
// suggested, by Category name, and Accepting with one records the Rules
// that gave it. Rules agreeing on a Category give one suggestion naming
// them all (rules-and-suggestions story 8).
func TestConflictingAndAgreeingRules(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	bakery := f.createCategory(t, "Bakery", "EXPENSE")
	fees := f.createCategory(t, "Bank fees", "EXPENSE")

	byParty := f.createRule(t, "By Party", groceries, partyContains("mercadona"))
	byDescription := f.createRule(t, "By description", groceries, ruleConditions{
		Description: &textCondition{Operator: "STARTS_WITH", Value: "compra"},
	})
	bread := f.createRule(t, "Bread", bakery, ruleConditions{
		Description: &textCondition{Operator: "CONTAINS", Value: "4532 mercadona"},
	})
	f.createRule(t, "Fees", fees, ruleConditions{Description: &textCondition{Operator: "CONTAINS", Value: "fee"}})

	rows := f.rowsByDescription(t)
	assertRuleSuggestions(t, rows[shop1],
		suggestion{CategoryID: bakery, RuleIDs: []string{bread.RuleID}},
		suggestion{CategoryID: groceries, RuleIDs: []string{byParty.RuleID, byDescription.RuleID}})

	f.accepted(t, shop1, map[string]any{"category_id": groceries})
	f.accepted(t, shop2, map[string]any{"category_id": bakery})

	rows = f.rowsByDescription(t)
	if s := rows[shop1].Source; s == nil || s.Kind != "RULE" || !sameSet(s.RuleIDs, []string{byParty.RuleID, byDescription.RuleID}) {
		t.Errorf("%s: category_source = %+v, want RULE naming both Groceries Rules", shop1, s)
	}

	if s := rows[shop2].Source; s == nil || s.Kind != "RULE" || !sameSet(s.RuleIDs, []string{bread.RuleID}) {
		t.Errorf("%s: category_source = %+v, want RULE naming %s", shop2, s, bread.RuleID)
	}
}

// An Expense Rule is skipped for a refund (money in), where learned
// suggestions apply instead; a Rule limited to money in is skipped for
// money out (rules-and-suggestions story 7).
func TestARuleThatDoesntFitTheDirectionIsSkipped(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	refunds := f.createCategory(t, "Refunds", "INCOME")

	f.accepted(t, refund, map[string]any{"category_id": refunds})
	f.createRule(t, "Mercadona", groceries, partyContains("mercadona"))

	// Another refund, in a later import.
	f.upload(t, "", "Date;Description;Payer;Payee;Merchant;Amount\n"+
		"25/01/2026;DEVOLUCION MERCADONA 2;MERCADONA;Me;;3,00\n", "2503.00", "").AssertJSON(t, http.StatusCreated, &struct{}{})

	assertSuggests(t, f.rowsByDescription(t)["DEVOLUCION MERCADONA 2"], suggestion{CategoryID: refunds, Source: "LEARNED"})

	onlyIn := partyContains("savings")
	onlyIn.Direction = "IN"
	f.createRule(t, "Savings back", refunds, onlyIn)

	assertSuggests(t, f.rowsByDescription(t)[saving])
}

// A disabled Rule suggests nothing until it is enabled again (story 10),
// and a deleted Rule suggests nothing at all.
func TestDisabledAndDeletedRulesSuggestNothing(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	r := f.createRule(t, "Mercadona", groceries, partyContains("mercadona"))
	f.changeRule(t, r.RuleID, map[string]any{"enabled": false}).AssertJSON(t, http.StatusOK, &ruleWritten{})

	assertSuggests(t, f.rowsByDescription(t)[shop1])

	f.changeRule(t, r.RuleID, map[string]any{"enabled": true}).AssertJSON(t, http.StatusOK, &ruleWritten{})
	assertRuleSuggestions(t, f.rowsByDescription(t)[shop1], suggestion{CategoryID: groceries, RuleIDs: []string{r.RuleID}})

	f.app.Do(t, http.MethodDelete, f.rulePath(r.RuleID), f.token, nil).AssertStatus(t, http.StatusNoContent)
	assertSuggests(t, f.rowsByDescription(t)[shop1])

	disabled := f.app.Post(t, f.rulesPath(), f.token, map[string]any{
		"name": "Off", "enabled": false, "conditions": partyContains("mercadona"), "category_id": groceries,
	})
	disabled.AssertJSON(t, http.StatusCreated, &ruleWritten{})
	assertSuggests(t, f.rowsByDescription(t)[shop1])
}

// Deleting a Rule leaves the Transactions it categorised as they are: their
// source still names it, though reading it is 404.
func TestADeletedRuleStaysInTheSource(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	r := f.createRule(t, "Mercadona", groceries, partyContains("mercadona"))
	a := f.accepted(t, shop1, map[string]any{"category_id": groceries})

	f.app.Do(t, http.MethodDelete, f.rulePath(r.RuleID), f.token, nil).AssertStatus(t, http.StatusNoContent)

	got := f.rowsByDescription(t)[shop1]
	if got.Source == nil || got.Source.Kind != "RULE" || !sameSet(got.Source.RuleIDs, []string{r.RuleID}) {
		t.Errorf("category_source = %+v, want RULE naming the deleted %s", got.Source, r.RuleID)
	}

	if got.TransactionID != a.TransactionID {
		t.Errorf("transaction_id = %s, want %s", got.TransactionID, a.TransactionID)
	}

	f.app.Get(t, f.rulePath(r.RuleID), f.token).AssertProblem(t, http.StatusNotFound, "about:blank")

	// A later change by a User makes it MANUAL.
	f.setCategory(t, a.TransactionID, groceries).AssertJSON(t, http.StatusOK, &struct{}{})
	assertSource(t, f.rowsByDescription(t)[shop1], "MANUAL")
}

// Suggestions after a Rule survive a rebuild: Rule and Imported transaction
// folds agree with their events.
func TestRuleSuggestionsSurviveARebuild(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newLearningFixture(t, app, "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	f.createRule(t, "Mercadona", groceries, partyContains("mercadona"))
	f.accepted(t, shop1, map[string]any{"category_id": groceries})

	before := f.rowsByDescription(t)

	app.Rebuild(t)

	if after := f.rowsByDescription(t); !sameJSON(t, after, before) {
		t.Errorf("after rebuild:\n  %+v\nbefore:\n  %+v", after, before)
	}
}
