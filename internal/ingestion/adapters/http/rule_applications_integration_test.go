//go:build integration

package http_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

type previewItem struct {
	ImportedTransactionID string          `json:"imported_transaction_id"`
	TransactionID         string          `json:"transaction_id"`
	AccountID             string          `json:"account_id"`
	BookingDate           string          `json:"booking_date"`
	Amount                money           `json:"amount"`
	Party                 string          `json:"party"`
	Description           string          `json:"description"`
	CurrentCategoryID     string          `json:"current_category_id"`
	CurrentSource         *categorySource `json:"current_source"`
	NewCategoryID         string          `json:"new_category_id"`
	OverlappingRuleIDs    []string        `json:"overlapping_rule_ids"`
}

type rulePreview struct {
	Count      int           `json:"count"`
	Items      []previewItem `json:"items"`
	NextCursor string        `json:"next_cursor"`
}

type ruleApplication struct {
	RuleApplicationID string `json:"rule_application_id"`
	RuleID            string `json:"rule_id"`
	AppliedAt         string `json:"applied_at"`
	AppliedBy         string `json:"applied_by"`
	Count             int    `json:"count"`
	UndoneAt          string `json:"undone_at"`
	UndoneBy          string `json:"undone_by"`
}

type applicationItem struct {
	ImportedTransactionID string          `json:"imported_transaction_id"`
	TransactionID         string          `json:"transaction_id"`
	PreviousCategoryID    string          `json:"previous_category_id"`
	PreviousSource        *categorySource `json:"previous_source"`
	AppliedCategoryID     string          `json:"applied_category_id"`
	Outcome               string          `json:"outcome"`
}

type undoResult struct {
	RuleApplication ruleApplication `json:"rule_application"`
	Restored        int             `json:"restored"`
	Skipped         int             `json:"skipped"`
}

type staleProblem struct {
	ExpectedCount int `json:"expected_count"`
	Count         int `json:"count"`
}

func descriptionContains(value string) ruleConditions {
	return ruleConditions{Description: &textCondition{Operator: "CONTAINS", Value: value}}
}

func (f acceptFixture) householdPath() string {
	return apitest.RealmPath + "/households/" + f.household
}

func (f acceptFixture) preview(t *testing.T, query string, body map[string]any) *apitest.Response {
	t.Helper()

	return f.app.Post(t, f.householdPath()+"/rule-previews"+query, f.token, body)
}

func (f acceptFixture) previewed(t *testing.T, query, category string, c ruleConditions, ruleID string) rulePreview {
	t.Helper()

	body := map[string]any{"conditions": c, "category_id": category}
	if ruleID != "" {
		body["rule_id"] = ruleID
	}

	var p rulePreview
	f.preview(t, query, body).AssertJSON(t, http.StatusOK, &p)

	return p
}

// applied creates a Rule applied retroactively to count Transactions, and
// returns it with its Rule application.
func (f acceptFixture) applied(t *testing.T, name, category string, c ruleConditions, count int) ruleWritten {
	t.Helper()

	var w ruleWritten
	f.postRule(t, name, category, c, map[string]any{"apply_retroactively": true, "expected_count": count}).
		AssertJSON(t, http.StatusCreated, &w)

	return w
}

func (f acceptFixture) applications(t *testing.T, query string) page[ruleApplication] {
	t.Helper()

	var p page[ruleApplication]
	f.app.Get(t, f.householdPath()+"/rule-applications"+query, f.token).AssertJSON(t, http.StatusOK, &p)

	return p
}

func (f acceptFixture) applicationItems(t *testing.T, id, query string) page[applicationItem] {
	t.Helper()

	var p page[applicationItem]
	f.app.Get(t, f.householdPath()+"/rule-applications/"+id+"/items"+query, f.token).AssertJSON(t, http.StatusOK, &p)

	return p
}

func (f acceptFixture) undo(t *testing.T, id string) *apitest.Response {
	t.Helper()

	return f.app.Do(t, http.MethodPost, f.householdPath()+"/rule-applications/"+id+"/undo", f.token, nil)
}

func (f acceptFixture) undone(t *testing.T, id string) undoResult {
	t.Helper()

	var u undoResult
	f.undo(t, id).AssertJSON(t, http.StatusOK, &u)

	return u
}

// categoryOf is the Category the Ledger books the Transaction to.
func (f acceptFixture) categoryOf(t *testing.T, transactionID string) string {
	t.Helper()

	for _, tr := range f.listed(t, "") {
		if tr.TransactionID == transactionID {
			return tr.CategoryID
		}
	}

	t.Fatalf("transaction %s isn't listed", transactionID)

	return ""
}

// assertRow checks the row's Category source, and, through the Ledger, the
// Category its Transaction is booked to.
func (f acceptFixture) assertRow(t *testing.T, description, kind, category string, ruleIDs ...string) {
	t.Helper()

	r := f.rowsByDescription(t)[description]
	assertSource(t, r, kind)

	if r.Source != nil && !sameSet(r.Source.RuleIDs, ruleIDs) {
		t.Errorf("%s: category_source names Rules %v, want %v", description, r.Source.RuleIDs, ruleIDs)
	}

	if got := f.categoryOf(t, r.TransactionID); got != category {
		t.Errorf("%s: booked to %s, want %s", description, got, category)
	}
}

func previewed(items []previewItem) []string {
	out := make([]string, 0, len(items))
	for _, i := range items {
		out = append(out, i.Description)
	}

	return out
}

// applyFixture is the learning statement with:
//   - shop1 Accepted into Household by hand (MANUAL);
//   - shop2 Accepted into Household as learned from it (LEARNED);
//   - fee1 Accepted in Uncategorised (no source);
//   - fee2 Accepted into Groceries as the Rule Fees suggests (RULE);
//   - the refund pending, and the payment to savings Accepted as a
//     Transfer to a cash Account.
type applyFixture struct {
	acceptFixture
	groceries, household, uncategorised string
	fees                                rule
}

func newApplyFixture(t *testing.T, app *apitest.App, subject string) applyFixture {
	t.Helper()

	f := applyFixture{acceptFixture: newLearningFixture(t, app, subject)}
	f.groceries = f.createCategory(t, "Groceries", "EXPENSE")
	f.household = f.createCategory(t, "Household", "EXPENSE")
	f.uncategorised = f.categories(t)["Uncategorised"].CategoryID

	f.accepted(t, shop1, map[string]any{"category_id": f.household})
	f.accepted(t, shop2, map[string]any{"category_id": f.household})
	f.accepted(t, fee1, map[string]any{})
	f.fees = f.createRule(t, "Fees", f.groceries, ruleConditions{
		Description: &textCondition{Operator: "STARTS_WITH", Value: "maintenance"},
	})
	f.accepted(t, fee2, map[string]any{"category_id": f.groceries})
	f.accepted(t, saving, map[string]any{"transfer_account_id": f.addCash(t, "Wallet", "EUR", "0.00")})

	rows := f.rowsByDescription(t)
	for d, want := range map[string]string{shop1: "MANUAL", shop2: "LEARNED", fee1: "", fee2: "RULE", saving: ""} {
		assertSource(t, rows[d], want)
	}

	return f
}

// The preview lists exactly the Accepted, non-Manual rows that aren't
// Transfer legs, that the definition matches and fits, and whose Category
// differs, latest first and paged, each with the other enabled Rules that
// match it; it records nothing (rules-and-suggestions story 14).
func TestPreviewingARule(t *testing.T) {
	t.Parallel()
	f := newApplyFixture(t, apitest.Start(t), "alice")
	before := f.rowsByDescription(t)

	// "a" is in every description; the refund is pending, and Groceries
	// doesn't fit money in anyway.
	first := f.previewed(t, "?limit=1", f.groceries, descriptionContains("a"), "")

	if first.Count != 2 || len(first.Items) != 1 || first.NextCursor == "" {
		t.Fatalf("first page = %+v, want 2 in all, 1 on the page and a next_cursor", first)
	}

	second := f.previewed(t, "?limit=1&cursor="+first.NextCursor, f.groceries, descriptionContains("a"), "")

	if second.Count != 2 || len(second.Items) != 1 || second.NextCursor != "" {
		t.Fatalf("second page = %+v, want the last one", second)
	}

	items := slices.Concat(first.Items, second.Items)
	if got := previewed(items); !slices.Equal(got, []string{fee1, shop2}) {
		t.Errorf("previewed %v, want %v: latest Booking date first", got, []string{fee1, shop2})
	}

	fee, shop := items[0], items[1]

	if fee.CurrentCategoryID != f.uncategorised || fee.CurrentSource != nil || fee.NewCategoryID != f.groceries ||
		!slices.Equal(fee.OverlappingRuleIDs, []string{f.fees.RuleID}) || string(fee.Amount.Amount) != "-2.00" {
		t.Errorf("fee = %+v, want from Uncategorised with no source to Groceries, Fees overlapping", fee)
	}

	if shop.CurrentCategoryID != f.household || shop.CurrentSource == nil || shop.CurrentSource.Kind != "LEARNED" ||
		shop.Party == "" || len(shop.OverlappingRuleIDs) != 0 || shop.TransactionID != before[shop2].TransactionID {
		t.Errorf("shop = %+v, want shop2 from Household (LEARNED) with no overlap", shop)
	}

	// The Rule being changed isn't overlapping itself.
	if p := f.previewed(t, "", f.household, descriptionContains("maintenance"), f.fees.RuleID); p.Count != 2 ||
		len(p.Items[0].OverlappingRuleIDs) != 0 {
		t.Errorf("preview of Fees to Household = %+v, want both fees, not overlapping Fees", p)
	}

	if after := f.rowsByDescription(t); !sameJSON(t, after, before) {
		t.Errorf("a preview changed rows:\n  %+v\nwas\n  %+v", after, before)
	}

	assertRuleRefused(t, f.preview(t, "", map[string]any{
		"conditions": ruleConditions{Direction: "OUT"}, "category_id": f.groceries,
	}), "NO_TEXT_CONDITION")
	f.preview(t, "", map[string]any{
		"conditions": descriptionContains("a"), "category_id": f.groceries, "rule_id": f.household,
	}).AssertProblem(t, http.StatusNotFound, "about:blank")
	f.preview(t, "?cursor=nope", map[string]any{"conditions": descriptionContains("a"), "category_id": f.groceries}).
		AssertProblem(t, http.StatusBadRequest, "/problems/invalid-cursor")
}

// A new Rule applied retroactively with the preview's count recategorises
// what the preview listed, through the Ledger, and records a Rule
// application; with another count nothing is recorded (stories 11, 13).
func TestCreatingARuleThatApplies(t *testing.T) {
	t.Parallel()
	f := newApplyFixture(t, apitest.Start(t), "alice")
	before := f.rowsByDescription(t)

	assertMonth(t, f.month(t, "2026-01"), "OPEN", 1, 0, 1)

	res := f.postRule(t, "Everything", f.groceries, descriptionContains("a"),
		map[string]any{"apply_retroactively": true, "expected_count": 3})
	res.AssertProblem(t, http.StatusConflict, "/problems/rule-preview-stale")

	var stale staleProblem
	if err := json.Unmarshal(res.Body, &stale); err != nil {
		t.Fatal(err)
	}

	if stale != (staleProblem{ExpectedCount: 3, Count: 2}) {
		t.Errorf("stale = %+v, want expected_count 3 and count 2", stale)
	}

	if l := f.listRules(t, ""); len(l.Items) != 1 || !sameJSON(t, f.rowsByDescription(t), before) {
		t.Errorf("a stale apply recorded something: rules %+v", l.Items)
	}

	w := f.applied(t, "Everything", f.groceries, descriptionContains("a"), 2)
	if w.RuleApplicationID == "" {
		t.Fatalf("created %+v, want a rule_application_id", w)
	}

	id := w.Rule.RuleID
	f.assertRow(t, shop2, "RULE", f.groceries, id)
	f.assertRow(t, fee1, "RULE", f.groceries, id)
	f.assertRow(t, shop1, "MANUAL", f.household)
	f.assertRow(t, fee2, "RULE", f.groceries, f.fees.RuleID)

	// The Ledger counted the Uncategorised fee out.
	assertMonth(t, f.month(t, "2026-01"), "OPEN", 1, 0, 0)

	apps := f.applications(t, "?rule_id="+id)
	if len(apps.Items) != 1 || apps.Items[0].RuleApplicationID != w.RuleApplicationID || apps.Items[0].Count != 2 ||
		apps.Items[0].AppliedBy == "" || apps.Items[0].UndoneAt != "" {
		t.Errorf("rule applications = %+v, want %s with 2 Transactions, not undone", apps.Items, w.RuleApplicationID)
	}

	items := f.applicationItems(t, w.RuleApplicationID, "")
	byRow := map[string]applicationItem{}

	for _, i := range items.Items {
		byRow[i.ImportedTransactionID] = i
		if i.Outcome != "APPLIED" || i.AppliedCategoryID != f.groceries {
			t.Errorf("item = %+v, want APPLIED to Groceries", i)
		}
	}

	shop, fee := byRow[before[shop2].ImportedTransactionID], byRow[before[fee1].ImportedTransactionID]

	if shop.PreviousCategoryID != f.household || shop.PreviousSource == nil || shop.PreviousSource.Kind != "LEARNED" ||
		shop.TransactionID != before[shop2].TransactionID {
		t.Errorf("shop2 item = %+v, want from Household, LEARNED", shop)
	}

	if fee.PreviousCategoryID != f.uncategorised || fee.PreviousSource != nil {
		t.Errorf("fee1 item = %+v, want from Uncategorised with no source", fee)
	}

	// Nothing left to change: a count of 0 records no Rule application.
	if again := f.applied(t, "Again", f.groceries, descriptionContains("a"), 0); again.RuleApplicationID != "" {
		t.Errorf("an apply of 0 recorded %s", again.RuleApplicationID)
	}

	if all := f.applications(t, ""); len(all.Items) != 1 {
		t.Errorf("rule applications = %+v, want only the first", all.Items)
	}
}

// apply_retroactively and expected_count go together, and only with a
// request that applies; a rename alone applies nothing.
func TestApplyingNeedsTheExpectedCount(t *testing.T) {
	t.Parallel()
	f := newApplyFixture(t, apitest.Start(t), "alice")

	for name, extra := range map[string]map[string]any{
		"apply without a count": {"apply_retroactively": true},
		"a count without apply": {"expected_count": 0},
	} {
		if res := f.postRule(t, "R", f.groceries, partyContains("x"), extra); res.Status != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, res.Status, res.Body)
		}
	}

	for name, body := range map[string]map[string]any{
		"a rename with a count":          {"name": "Renamed", "expected_count": 0},
		"a change without a count":       {"category_id": f.household},
		"apply on an enabled Rule":       {"enabled": true, "apply_retroactively": true, "expected_count": 0},
		"apply while disabling":          {"enabled": false, "apply_retroactively": true, "expected_count": 0},
		"conditions without a count":     {"conditions": partyContains("lidl")},
		"apply without enabling a thing": {"apply_retroactively": true, "expected_count": 0},
	} {
		if res := f.changeRule(t, f.fees.RuleID, body); res.Status != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, res.Status, res.Body)
		}
	}

	var w ruleWritten
	f.changeRule(t, f.fees.RuleID, map[string]any{"name": "Bank fees"}).AssertJSON(t, http.StatusOK, &w)

	if w.RuleApplicationID != "" || w.Rule.Name != "Bank fees" {
		t.Errorf("renamed = %+v, want renamed and no Rule application", w)
	}

	if l := f.applications(t, ""); len(l.Items) != 0 {
		t.Errorf("rule applications = %+v, want none", l.Items)
	}
}

// A change to a Rule's conditions or Category always applies it, and it
// overwrites another Rule's Category but never a Manual one; enabling with
// apply_retroactively applies it (stories 12, 13).
func TestChangingOrEnablingARuleApplies(t *testing.T) {
	t.Parallel()
	f := newApplyFixture(t, apitest.Start(t), "alice")

	// Fees to Household: both fees, the one Fees categorised too.
	p := f.previewed(t, "", f.household, descriptionContains("maintenance"), f.fees.RuleID)

	var w ruleWritten
	f.changeRule(t, f.fees.RuleID, map[string]any{
		"conditions": descriptionContains("maintenance"), "category_id": f.household, "expected_count": p.Count,
	}).AssertJSON(t, http.StatusOK, &w)

	if p.Count != 2 || w.RuleApplicationID == "" || w.Rule.CategoryID != f.household {
		t.Fatalf("preview %d, changed %+v: want 2 applied", p.Count, w)
	}

	f.assertRow(t, fee1, "RULE", f.household, f.fees.RuleID)
	f.assertRow(t, fee2, "RULE", f.household, f.fees.RuleID)

	// A stale count is refused, and the Rule keeps its definition.
	f.changeRule(t, f.fees.RuleID, map[string]any{"category_id": f.groceries, "expected_count": 1}).
		AssertProblem(t, http.StatusConflict, "/problems/rule-preview-stale")

	var got rule
	f.app.Get(t, f.rulePath(f.fees.RuleID), f.token).AssertJSON(t, http.StatusOK, &got)

	if got.CategoryID != f.household {
		t.Errorf("after a stale change the Rule's Category is %s, want Household", got.CategoryID)
	}

	// A disabled Rule enabled with apply_retroactively applies; the Manual
	// shop1 is never touched.
	mercadona := f.createRule(t, "Mercadona", f.groceries, partyContains("mercadona"))
	f.changeRule(t, mercadona.RuleID, map[string]any{"enabled": false}).AssertJSON(t, http.StatusOK, &ruleWritten{})

	if p := f.previewed(t, "", f.groceries, partyContains("mercadona"), mercadona.RuleID); p.Count != 1 {
		t.Fatalf("preview = %+v, want only shop2", p)
	}

	f.changeRule(t, mercadona.RuleID, map[string]any{"enabled": true, "apply_retroactively": true, "expected_count": 1}).
		AssertJSON(t, http.StatusOK, &w)

	if w.RuleApplicationID == "" || !w.Rule.Enabled {
		t.Errorf("enabled = %+v, want enabled and applied", w)
	}

	f.assertRow(t, shop2, "RULE", f.groceries, mercadona.RuleID)
	f.assertRow(t, shop1, "MANUAL", f.household)

	if l := f.applications(t, ""); len(l.Items) != 2 || l.Items[0].RuleApplicationID != w.RuleApplicationID {
		t.Errorf("rule applications = %+v, want 2, newest first", l.Items)
	}
}

// Undo gives every untouched row its previous Category and source back,
// once (stories 15, 16).
func TestUndoingARuleApplication(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newApplyFixture(t, app, "alice")
	before := f.rowsByDescription(t)

	w := f.applied(t, "Everything", f.groceries, descriptionContains("a"), 2)

	u := f.undone(t, w.RuleApplicationID)
	if u.Restored != 2 || u.Skipped != 0 || u.RuleApplication.UndoneAt == "" ||
		u.RuleApplication.UndoneBy != u.RuleApplication.AppliedBy || u.RuleApplication.Count != 2 {
		t.Errorf("undo = %+v, want 2 restored, undone by who applied it", u)
	}

	f.assertRow(t, shop2, "LEARNED", f.household)
	f.assertRow(t, fee1, "", f.uncategorised)
	assertMonth(t, f.month(t, "2026-01"), "OPEN", 1, 0, 1)

	if after := f.rowsByDescription(t); !sameJSON(t, after, before) {
		t.Errorf("after undo:\n  %+v\nbefore the apply:\n  %+v", after, before)
	}

	for _, i := range f.applicationItems(t, w.RuleApplicationID, "").Items {
		if i.Outcome != "RESTORED" {
			t.Errorf("item = %+v, want RESTORED", i)
		}
	}

	f.undo(t, w.RuleApplicationID).AssertProblem(t, http.StatusConflict, "/problems/rule-application-undone")

	// The Rule keeps its definition.
	var got rule
	f.app.Get(t, f.rulePath(w.Rule.RuleID), f.token).AssertJSON(t, http.StatusOK, &got)

	if !sameJSON(t, got, w.Rule) {
		t.Errorf("rule after undo = %+v, want %+v", got, w.Rule)
	}
}

// Undo leaves alone, and says so, a row recategorised since, one reversed
// since, and one whose previous Category is Uncategorised in a month since
// closed; it still works after the Rule is deleted, and restores Rule
// sources naming deleted Rules. A rebuild gives the same Rule application.
func TestUndoSkipsWhatChangedSince(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newLearningFixture(t, app, "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	household := f.createCategory(t, "Household", "EXPENSE")

	old := f.createRule(t, "Old", household, partyContains("mercadona"))
	shopA := f.accepted(t, shop1, map[string]any{"category_id": household})
	shopB := f.accepted(t, shop2, map[string]any{"category_id": household})
	f.app.Do(t, http.MethodDelete, f.rulePath(old.RuleID), f.token, nil).AssertStatus(t, http.StatusNoContent)

	f.accepted(t, fee1, map[string]any{})
	feeB := f.accepted(t, fee2, map[string]any{})
	f.accepted(t, refund, map[string]any{"category_id": f.createCategory(t, "Refunds", "INCOME")})
	f.discard(t, saving).AssertJSON(t, http.StatusOK, &struct{}{})

	// Every Mercadona payment and both fees.
	w := f.applied(t, "Everything", groceries, descriptionContains("a"), 4)

	f.setCategory(t, shopB.TransactionID, household).AssertJSON(t, http.StatusOK, &struct{}{})
	f.reversed(t, feeB.TransactionID)
	f.discard(t, fee2).AssertJSON(t, http.StatusOK, &struct{}{})
	f.closed(t, "2026-01", "2602.00")
	f.app.Do(t, http.MethodDelete, f.rulePath(w.Rule.RuleID), f.token, nil).AssertStatus(t, http.StatusNoContent)

	u := f.undone(t, w.RuleApplicationID)
	if u.Restored != 1 || u.Skipped != 3 {
		t.Errorf("undo = %+v, want 1 restored and 3 skipped", u)
	}

	rows := f.rowsByDescription(t)
	outcomes := map[string]string{}
	items := f.applicationItems(t, w.RuleApplicationID, "?limit=3")
	more := f.applicationItems(t, w.RuleApplicationID, "?cursor="+items.NextCursor)

	for _, i := range append(items.Items, more.Items...) {
		for d, r := range rows {
			if r.ImportedTransactionID == i.ImportedTransactionID {
				outcomes[d] = i.Outcome
			}
		}
	}

	want := map[string]string{
		shop1: "RESTORED", shop2: "SKIPPED_CHANGED", fee1: "SKIPPED_CLOSED_MONTH", fee2: "SKIPPED_REVERSED",
	}
	if !sameJSON(t, outcomes, want) {
		t.Errorf("outcomes = %v, want %v", outcomes, want)
	}

	f.assertRow(t, shop1, "RULE", household, old.RuleID)
	f.assertRow(t, shop2, "MANUAL", household)
	f.assertRow(t, fee1, "RULE", groceries, w.Rule.RuleID)

	if shopA.TransactionID != rows[shop1].TransactionID {
		t.Errorf("shop1 is booked by %s, want %s still", rows[shop1].TransactionID, shopA.TransactionID)
	}

	beforeRebuild := []any{f.applications(t, ""), f.applicationItems(t, w.RuleApplicationID, ""), f.rowsByDescription(t)}

	app.Rebuild(t)

	afterRebuild := []any{f.applications(t, ""), f.applicationItems(t, w.RuleApplicationID, ""), f.rowsByDescription(t)}
	if !sameJSON(t, afterRebuild, beforeRebuild) {
		t.Errorf("after rebuild:\n  %+v\nbefore:\n  %+v", afterRebuild, beforeRebuild)
	}
}

// Another Household's Rule applications are 404.
func TestRuleApplicationsAreTheHouseholds(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newApplyFixture(t, app, "alice")
	other := newLearningFixture(t, app, "bob")

	w := f.applied(t, "Everything", f.groceries, descriptionContains("a"), 2)
	path := other.householdPath() + "/rule-applications/" + w.RuleApplicationID

	other.app.Get(t, path+"/items", other.token).AssertProblem(t, http.StatusNotFound, "about:blank")
	other.app.Do(t, http.MethodPost, path+"/undo", other.token, nil).AssertProblem(t, http.StatusNotFound, "about:blank")

	if l := other.applications(t, ""); len(l.Items) != 0 {
		t.Errorf("bob sees %+v", l.Items)
	}
}

// A User recategorising a Transaction while a Rule is applied to it: the
// version check makes one of them see the other, and the books agree
// whichever wins.
func TestApplyingARuleRacingARecategorisation(t *testing.T) {
	t.Parallel()

	for range 3 {
		f := newApplyFixture(t, apitest.Start(t), "alice")
		shop := f.rowsByDescription(t)[shop2]
		other := f.createCategory(t, "Other", "EXPENSE")

		var (
			wg       sync.WaitGroup
			apply    *apitest.Response
			recolour *apitest.Response
		)

		wg.Go(func() {
			apply = f.postRule(t, "Mercadona", f.groceries, partyContains("mercadona"),
				map[string]any{"apply_retroactively": true, "expected_count": 1})
		})
		wg.Go(func() { recolour = f.setCategory(t, shop.TransactionID, other) })
		wg.Wait()

		if recolour.Status != http.StatusOK {
			t.Fatalf("setCategory: %d %s", recolour.Status, recolour.Body)
		}

		// The User's choice is the last word either way: applied first and
		// then recategorised, or seen as Manual and so not applied (a
		// stale count).
		switch apply.Status {
		case http.StatusCreated, http.StatusConflict:
		default:
			t.Fatalf("createRule: %d %s", apply.Status, apply.Body)
		}

		f.assertRow(t, shop2, "MANUAL", other)
	}
}
