//go:build integration

package http_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

type textCondition struct {
	Operator string `json:"operator"`
	Value    string `json:"value"`
}

type ruleConditions struct {
	Party       *textCondition `json:"party,omitempty"`
	Description *textCondition `json:"description,omitempty"`
	AccountID   string         `json:"account_id,omitempty"`
	Direction   string         `json:"direction,omitempty"`
}

type rule struct {
	RuleID     string         `json:"rule_id"`
	Name       string         `json:"name"`
	Enabled    bool           `json:"enabled"`
	Conditions ruleConditions `json:"conditions"`
	CategoryID string         `json:"category_id"`
	CreatedAt  string         `json:"created_at"`
	UpdatedAt  string         `json:"updated_at"`
}

type ruleWritten struct {
	Rule              rule   `json:"rule"`
	RuleApplicationID string `json:"rule_application_id"`
}

func partyContains(value string) ruleConditions {
	return ruleConditions{Party: &textCondition{Operator: "CONTAINS", Value: value}}
}

func (f acceptFixture) rulesPath() string { return "/api/households/" + f.household + "/rules" }

func (f acceptFixture) rulePath(id string) string { return f.rulesPath() + "/" + id }

func (f acceptFixture) postRule(t *testing.T, name, category string, c ruleConditions, extra ...map[string]any) *apitest.Response {
	t.Helper()

	body := map[string]any{"name": name, "enabled": true, "conditions": c, "category_id": category}
	for _, e := range extra {
		for k, v := range e {
			body[k] = v
		}
	}

	return f.app.Post(t, f.rulesPath(), f.token, body)
}

func (f acceptFixture) createRule(t *testing.T, name, category string, c ruleConditions) rule {
	t.Helper()

	var w ruleWritten
	f.postRule(t, name, category, c).AssertJSON(t, http.StatusCreated, &w)

	if w.RuleApplicationID != "" {
		t.Errorf("created %s with rule_application_id %s, want none", name, w.RuleApplicationID)
	}

	return w.Rule
}

func (f acceptFixture) changeRule(t *testing.T, id string, body map[string]any) *apitest.Response {
	t.Helper()

	return f.app.Patch(t, f.rulePath(id), f.token, body)
}

func (f acceptFixture) listRules(t *testing.T, query string) page[rule] {
	t.Helper()

	var p page[rule]
	f.app.Get(t, f.rulesPath()+query, f.token).AssertJSON(t, http.StatusOK, &p)

	return p
}

// assertRuleRefused checks a 422 invalid-rule with the reason.
func assertRuleRefused(t *testing.T, r *apitest.Response, reason string) {
	t.Helper()

	r.AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-rule")

	var p struct {
		Reason string `json:"reason"`
	}

	if err := json.Unmarshal(r.Body, &p); err != nil {
		t.Fatal(err)
	}

	if p.Reason != reason {
		t.Errorf("reason = %q, want %q; body: %s", p.Reason, reason, r.Body)
	}
}

// A member creates a Rule, reads it, finds it in the list by name, renames,
// disables and enables it, and deletes it; its name can then be used again
// (rules-and-suggestions stories 6, 10).
func TestARulesLife(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	created := f.createRule(t, "  Supermarket ", groceries, ruleConditions{
		Party:       &textCondition{Operator: "CONTAINS", Value: " mercadona "},
		Description: &textCondition{Operator: "STARTS_WITH", Value: "COMPRA"},
		AccountID:   f.account, Direction: "OUT",
	})

	want := rule{
		RuleID: created.RuleID, Name: "Supermarket", Enabled: true, CategoryID: groceries,
		Conditions: ruleConditions{
			Party:       &textCondition{Operator: "CONTAINS", Value: "mercadona"},
			Description: &textCondition{Operator: "STARTS_WITH", Value: "COMPRA"},
			AccountID:   f.account, Direction: "OUT",
		},
		CreatedAt: created.CreatedAt, UpdatedAt: created.UpdatedAt,
	}

	if !sameJSON(t, created, want) || created.CreatedAt == "" {
		t.Errorf("created = %+v, want %+v", created, want)
	}

	var got rule
	f.app.Get(t, f.rulePath(created.RuleID), f.token).AssertJSON(t, http.StatusOK, &got)

	if !sameJSON(t, got, created) {
		t.Errorf("got = %+v, want %+v", got, created)
	}

	var w ruleWritten
	f.changeRule(t, created.RuleID, map[string]any{"name": "Mercadona", "enabled": false}).
		AssertJSON(t, http.StatusOK, &w)

	if w.Rule.Name != "Mercadona" || w.Rule.Enabled || w.Rule.Conditions.Direction != "OUT" || w.Rule.CategoryID != groceries {
		t.Errorf("changed = %+v, want renamed and disabled, the rest kept", w.Rule)
	}

	f.changeRule(t, created.RuleID, map[string]any{"enabled": true}).AssertJSON(t, http.StatusOK, &w)

	if !w.Rule.Enabled {
		t.Errorf("enabled = %+v", w.Rule)
	}

	f.app.Do(t, http.MethodDelete, f.rulePath(created.RuleID), f.token, nil).AssertStatus(t, http.StatusNoContent)

	f.app.Get(t, f.rulePath(created.RuleID), f.token).AssertProblem(t, http.StatusNotFound, "about:blank")
	f.changeRule(t, created.RuleID, map[string]any{"enabled": false}).AssertProblem(t, http.StatusNotFound, "about:blank")
	f.app.Do(t, http.MethodDelete, f.rulePath(created.RuleID), f.token, nil).AssertProblem(t, http.StatusNotFound, "about:blank")

	if l := f.listRules(t, ""); len(l.Items) != 0 {
		t.Errorf("rules after delete = %+v, want none", l.Items)
	}

	f.createRule(t, "Mercadona", groceries, partyContains("mercadona"))
}

// Rules are listed by name, ignoring case and accents, a page at a time.
func TestRulesAreListedByName(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	for _, name := range []string{"lidl", "Éroski", "Aldi", "carrefour"} {
		f.createRule(t, name, groceries, partyContains(name))
	}

	first := f.listRules(t, "?limit=3")
	if names(first.Items) != "Aldi,carrefour,Éroski" || first.NextCursor == "" {
		t.Fatalf("first page = %s (next %q)", names(first.Items), first.NextCursor)
	}

	second := f.listRules(t, "?limit=3&cursor="+first.NextCursor)
	if names(second.Items) != "lidl" || second.NextCursor != "" {
		t.Errorf("second page = %s (next %q)", names(second.Items), second.NextCursor)
	}

	f.app.Get(t, f.rulesPath()+"?cursor=nope", f.token).AssertProblem(t, http.StatusBadRequest, "/problems/invalid-cursor")
}

func names(rules []rule) string {
	out := ""

	for n, r := range rules {
		if n > 0 {
			out += ","
		}

		out += r.Name
	}

	return out
}

// Every way a Rule's definition is refused, and its Category and Account
// (rules-and-suggestions spec "Rules").
func TestRuleRefusals(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newLearningFixture(t, app, "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	salary := f.createCategory(t, "Salary", "INCOME")
	other := newLearningFixture(t, app, "bob")
	foreign := other.createCategory(t, "Groceries", "EXPENSE")

	assertRuleRefused(t, f.postRule(t, "R", groceries, ruleConditions{Direction: "OUT"}), "NO_TEXT_CONDITION")
	assertRuleRefused(t, f.postRule(t, "R", groceries, partyContains("  ")), "EMPTY_VALUE")
	assertRuleRefused(t, f.postRule(t, "R", groceries, ruleConditions{
		Party: &textCondition{Operator: "EQUALS", Value: "x"}, Description: &textCondition{Operator: "CONTAINS", Value: ""},
	}), "EMPTY_VALUE")

	in := partyContains("mercadona")
	in.Direction = "IN"
	assertRuleRefused(t, f.postRule(t, "R", groceries, in), "DIRECTION_CATEGORY_KIND")

	out := partyContains("acme")
	out.Direction = "OUT"
	assertRuleRefused(t, f.postRule(t, "R", salary, out), "DIRECTION_CATEGORY_KIND")

	elsewhere := partyContains("mercadona")
	elsewhere.AccountID = other.account
	assertRuleRefused(t, f.postRule(t, "R", groceries, elsewhere), "UNKNOWN_ACCOUNT")

	assertRuleRefused(t, f.postRule(t, "   ", groceries, partyContains("x")), "INVALID_NAME")
	assertRuleRefused(t, f.postRule(t, "R", groceries, ruleConditions{Party: &textCondition{Operator: "LIKE", Value: "x"}}),
		"UNKNOWN_OPERATOR")

	f.postRule(t, "R", f.categories(t)["Uncategorised"].CategoryID, partyContains("x")).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/internal-category")
	f.postRule(t, "R", foreign, partyContains("x")).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-category")

	// Refused on change too, validated with what the Rule keeps.
	r := f.createRule(t, "Mercadona", groceries, partyContains("mercadona"))
	assertRuleRefused(t, f.changeRule(t, r.RuleID, map[string]any{"name": " "}), "INVALID_NAME")
	assertRuleRefused(t, f.changeRule(t, r.RuleID, map[string]any{"conditions": ruleConditions{Direction: "OUT"}}),
		"NO_TEXT_CONDITION")
	f.changeRule(t, r.RuleID, map[string]any{"category_id": foreign}).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-category")

	if l := f.listRules(t, ""); len(l.Items) != 1 || !sameJSON(t, l.Items[0], r) {
		t.Errorf("rules = %+v, want only %+v unchanged", l.Items, r)
	}
}

// A Rule's name is unique in the Household, ignoring case, accents and
// spaces; another Household may use it.
func TestRuleNamesAreUniqueInTheHousehold(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newLearningFixture(t, app, "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	f.createRule(t, "Café Lua", groceries, partyContains("lua"))

	f.postRule(t, " CAFE  lua ", groceries, partyContains("lua")).AssertProblem(t, http.StatusConflict, "/problems/rule-name-taken")

	r := f.createRule(t, "Bakery", groceries, partyContains("bakery"))
	f.changeRule(t, r.RuleID, map[string]any{"name": "cafe lua"}).AssertProblem(t, http.StatusConflict, "/problems/rule-name-taken")

	other := newLearningFixture(t, app, "bob")
	other.createRule(t, "Café Lua", other.createCategory(t, "Groceries", "EXPENSE"), partyContains("lua"))
}

// Another Household's Rule doesn't exist for the caller.
func TestAnotherHouseholdsRuleIsNotFound(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newLearningFixture(t, app, "alice")
	other := newLearningFixture(t, app, "bob")

	r := other.createRule(t, "Mercadona", other.createCategory(t, "Groceries", "EXPENSE"), partyContains("mercadona"))

	f.app.Get(t, f.rulePath(r.RuleID), f.token).AssertProblem(t, http.StatusNotFound, "about:blank")
	f.changeRule(t, r.RuleID, map[string]any{"enabled": false}).AssertProblem(t, http.StatusNotFound, "about:blank")
	f.app.Do(t, http.MethodDelete, f.rulePath(r.RuleID), f.token, nil).AssertProblem(t, http.StatusNotFound, "about:blank")

	// Alice can't read Bob's Rules through her own token either.
	f.app.Get(t, other.rulesPath(), f.token).AssertProblem(t, http.StatusNotFound, "about:blank")
}

// Applying a Rule to Accepted Transactions comes in ticket 04: a request
// that would apply is refused, and nothing is recorded.
func TestApplyingARuleIsNotSupportedYet(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	household := f.createCategory(t, "Household", "EXPENSE")

	f.postRule(t, "R", groceries, partyContains("x"), map[string]any{"apply_retroactively": true}).
		AssertProblem(t, http.StatusBadRequest, "/problems/not-yet-supported")
	f.postRule(t, "R", groceries, partyContains("x"), map[string]any{"expected_count": 0}).
		AssertProblem(t, http.StatusBadRequest, "/problems/not-yet-supported")

	r := f.createRule(t, "Mercadona", groceries, partyContains("mercadona"))

	for _, body := range []map[string]any{
		{"conditions": partyContains("lidl")},
		{"category_id": household},
		{"name": "Renamed", "expected_count": 0},
		{"enabled": true, "apply_retroactively": true},
	} {
		f.changeRule(t, r.RuleID, body).AssertProblem(t, http.StatusBadRequest, "/problems/not-yet-supported")
	}

	// The same conditions and Category again change nothing, so apply
	// nothing.
	var w ruleWritten
	f.changeRule(t, r.RuleID, map[string]any{"conditions": partyContains("mercadona"), "category_id": groceries}).
		AssertJSON(t, http.StatusOK, &w)

	if l := f.listRules(t, ""); len(l.Items) != 1 || !sameJSON(t, l.Items[0], r) {
		t.Errorf("rules = %+v, want only %+v unchanged", l.Items, r)
	}
}

// Creating and deleting a Rule are safe to retry with an Idempotency-Key.
func TestRuleWritesAreIdempotent(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	body := map[string]any{"name": "Mercadona", "enabled": true, "conditions": partyContains("mercadona"), "category_id": groceries}

	var first, again ruleWritten
	f.app.PostWithKey(t, f.rulesPath(), f.token, "create-1", body).AssertJSON(t, http.StatusCreated, &first)
	f.app.PostWithKey(t, f.rulesPath(), f.token, "create-1", body).AssertJSON(t, http.StatusCreated, &again)

	if first.Rule.RuleID != again.Rule.RuleID {
		t.Errorf("replay created %s, want %s again", again.Rule.RuleID, first.Rule.RuleID)
	}

	key := http.Header{"Idempotency-Key": {"delete-1"}}
	f.app.DoWithHeader(t, http.MethodDelete, f.rulePath(first.Rule.RuleID), f.token, key, nil).
		AssertStatus(t, http.StatusNoContent)
	f.app.DoWithHeader(t, http.MethodDelete, f.rulePath(first.Rule.RuleID), f.token, key, nil).
		AssertStatus(t, http.StatusNoContent)
}

// A rebuild gives every Rule the same fold.
func TestRulesSurviveARebuild(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newLearningFixture(t, app, "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	r := f.createRule(t, "Mercadona", groceries, partyContains("mercadona"))
	f.changeRule(t, r.RuleID, map[string]any{"enabled": false}).AssertJSON(t, http.StatusOK, &ruleWritten{})
	gone := f.createRule(t, "Lidl", groceries, partyContains("lidl"))
	f.app.Do(t, http.MethodDelete, f.rulePath(gone.RuleID), f.token, nil).AssertStatus(t, http.StatusNoContent)

	before := f.listRules(t, "")

	app.Rebuild(t)

	if after := f.listRules(t, ""); !sameJSON(t, after, before) {
		t.Errorf("after rebuild:\n  %+v\nbefore:\n  %+v", after, before)
	}

	f.app.Get(t, f.rulePath(gone.RuleID), f.token).AssertProblem(t, http.StatusNotFound, "about:blank")
}
