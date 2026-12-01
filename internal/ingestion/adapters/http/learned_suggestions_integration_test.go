//go:build integration

package http_test

import (
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// suggestion is one of a pending row's category_suggestions.
type suggestion struct {
	CategoryID string   `json:"category_id"`
	Source     string   `json:"source"`
	RuleIDs    []string `json:"rule_ids"`
}

// categorySource is an Accepted row's category_source.
type categorySource struct {
	Kind    string   `json:"kind"`
	RuleIDs []string `json:"rule_ids"`
}

// suggestedRow is an Imported transaction with its Category suggestions
// and source.
type suggestedRow struct {
	ImportedTransactionID string          `json:"imported_transaction_id"`
	TransactionID         string          `json:"transaction_id"`
	State                 string          `json:"state"`
	Description           string          `json:"description"`
	Suggestions           *[]suggestion   `json:"category_suggestions"`
	Source                *categorySource `json:"category_source"`
}

// learningStatement has, all in January 2026: two card payments at one
// shop whose merchant name differs only in case and spacing, a refund from
// it (money in), two bank fees with no names whose descriptions differ only
// in digits, and a payment to savings.
const learningStatement = "Date;Description;Payer;Payee;Merchant;Amount\n" +
	"02/01/2026;COMPRA 4532 MERCADONA 02/01;Me;;Mercadona;-40,00\n" +
	"09/01/2026;COMPRA 4532 MERCADONA 09/01;Me;; MERCADONA ;-35,00\n" +
	"10/01/2026;DEVOLUCION MERCADONA;MERCADONA;Me;;5,00\n" +
	"12/01/2026;MAINTENANCE FEE 0112;;;;-2,00\n" +
	"14/01/2026;MAINTENANCE FEE 1401;;;;-2,00\n" +
	"20/01/2026;Savings;Me;SAVINGS;;-100,00\n"

const (
	shop1  = "COMPRA 4532 MERCADONA 02/01"
	shop2  = "COMPRA 4532 MERCADONA 09/01"
	refund = "DEVOLUCION MERCADONA"
	fee1   = "MAINTENANCE FEE 0112"
	fee2   = "MAINTENANCE FEE 1401"
	saving = "Savings"
)

func newLearningFixture(t *testing.T, app *apitest.App, subject string) acceptFixture {
	t.Helper()

	return newNamedStatementFixture(t, app, subject, learningStatement)
}

// newNamedStatementFixture confirms the statement, read with the named()
// mapping, as an Account's first Statement import.
func newNamedStatementFixture(t *testing.T, app *apitest.App, subject, statement string) acceptFixture {
	t.Helper()

	base := newFixture(t, app, subject)
	f := importFixture{fixture: base, connection: base.create(t, map[string]any{
		"name": "Statement file", "kind": "STATEMENT_FILE_IMPORT", "csv_mapping": named(),
	}).ConnectionID}
	f.confirm(t, statement, "2500.00")

	pending := map[string]importedTransaction{}
	for _, i := range f.imported(t, "?state=PENDING").Items {
		pending[i.Description] = i
	}

	return acceptFixture{importFixture: f, pending: pending}
}

// rowsByDescription lists the Account's Imported transactions.
func (f acceptFixture) rowsByDescription(t *testing.T) map[string]suggestedRow {
	t.Helper()

	var p page[suggestedRow]
	f.app.Get(t, f.accountPath()+"/imported-transactions", f.token).AssertJSON(t, http.StatusOK, &p)

	out := map[string]suggestedRow{}
	for _, r := range p.Items {
		out[r.Description] = r
	}

	return out
}

func assertSuggests(t *testing.T, r suggestedRow, want ...suggestion) {
	t.Helper()

	if r.Suggestions == nil {
		t.Errorf("%s: no category_suggestions, want %+v", r.Description, want)

		return
	}

	got := *r.Suggestions
	if len(got) != len(want) {
		t.Errorf("%s: category_suggestions = %+v, want %+v", r.Description, got, want)

		return
	}

	for n := range want {
		if got[n].CategoryID != want[n].CategoryID || got[n].Source != want[n].Source {
			t.Errorf("%s: category_suggestions = %+v, want %+v", r.Description, got, want)
		}
	}
}

func assertSource(t *testing.T, r suggestedRow, want string) {
	t.Helper()

	got := ""
	if r.Source != nil {
		got = r.Source.Kind
	}

	if got != want {
		t.Errorf("%s: category_source = %q, want %q", r.Description, got, want)
	}

	if r.State != "PENDING" && r.Suggestions != nil {
		t.Errorf("%s: a %s row has category_suggestions %+v", r.Description, r.State, *r.Suggestions)
	}
}

// A row from a Party Accepted before suggests that Category, whatever the
// case and spacing of the name, but only in the same direction; Accepting
// with it records LEARNED, and with no suggestion MANUAL
// (rules-and-suggestions stories 1, 2).
func TestAPartyAcceptedBeforeSuggestsItsCategory(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	rows := f.rowsByDescription(t)
	assertSuggests(t, rows[shop2])

	f.accepted(t, shop1, map[string]any{"category_id": groceries})

	rows = f.rowsByDescription(t)
	assertSource(t, rows[shop1], "MANUAL")
	assertSuggests(t, rows[shop2], suggestion{CategoryID: groceries, Source: "LEARNED"})
	assertSuggests(t, rows[refund])
	assertSuggests(t, rows[saving])

	f.accepted(t, shop2, map[string]any{"category_id": groceries})
	assertSource(t, f.rowsByDescription(t)[shop2], "LEARNED")
}

// Choosing another Category than the suggestion records MANUAL.
func TestAcceptingAnotherCategoryThanTheSuggestionIsManual(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	household := f.createCategory(t, "Household", "EXPENSE")

	f.accepted(t, shop1, map[string]any{"category_id": groceries})
	f.accepted(t, shop2, map[string]any{"category_id": household})

	assertSource(t, f.rowsByDescription(t)[shop2], "MANUAL")
}

// A correction becomes the new suggestion, and the corrected Transaction's
// source is MANUAL; set back to Uncategorised it has none and teaches
// nothing (rules-and-suggestions story 3).
func TestACorrectedCategoryIsLearned(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	household := f.createCategory(t, "Household", "EXPENSE")

	a := f.accepted(t, shop1, map[string]any{"category_id": groceries})
	f.setCategory(t, a.TransactionID, household).AssertJSON(t, http.StatusOK, &struct{}{})

	rows := f.rowsByDescription(t)
	assertSource(t, rows[shop1], "MANUAL")
	assertSuggests(t, rows[shop2], suggestion{CategoryID: household, Source: "LEARNED"})

	f.setCategory(t, a.TransactionID, f.categories(t)["Uncategorised"].CategoryID).AssertJSON(t, http.StatusOK, &struct{}{})

	rows = f.rowsByDescription(t)
	assertSource(t, rows[shop1], "")
	assertSuggests(t, rows[shop2])
}

// Setting the Category a Rule or a suggestion gave marks it MANUAL all the
// same: the User chose it.
func TestSettingTheSameCategoryAgainIsManual(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	f.accepted(t, shop1, map[string]any{"category_id": groceries})
	a := f.accepted(t, shop2, map[string]any{"category_id": groceries})
	f.setCategory(t, a.TransactionID, groceries).AssertJSON(t, http.StatusOK, &struct{}{})

	assertSource(t, f.rowsByDescription(t)[shop2], "MANUAL")
}

// A row with no Party learns from rows whose description is the same once
// digits are ignored.
func TestARowWithNoPartyLearnsFromItsDescription(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	fees := f.createCategory(t, "Bank fees", "EXPENSE")

	f.accepted(t, fee1, map[string]any{"category_id": fees})

	assertSuggests(t, f.rowsByDescription(t)[fee2], suggestion{CategoryID: fees, Source: "LEARNED"})
}

// Uncategorised, a Transfer leg and a reversed Transaction teach nothing,
// and have no source.
func TestUncategorisedTransfersAndReversalsTeachNothing(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	wallet := f.addCash(t, "Wallet", "EUR", "0")

	f.accepted(t, shop1, nil)
	f.accepted(t, fee1, map[string]any{"transfer_account_id": wallet})

	rows := f.rowsByDescription(t)
	assertSource(t, rows[shop1], "")
	assertSource(t, rows[fee1], "")
	assertSuggests(t, rows[shop2])
	assertSuggests(t, rows[fee2])

	a := f.accepted(t, shop2, map[string]any{"category_id": groceries})
	f.reversed(t, a.TransactionID)

	rows = f.rowsByDescription(t)
	assertSource(t, rows[shop2], "")
	assertSuggests(t, rows[shop2])
}

// The latest Booking date wins.
func TestTheLatestAcceptedRowWins(t *testing.T) {
	t.Parallel()
	f := newLearningFixture(t, apitest.Start(t), "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	household := f.createCategory(t, "Household", "EXPENSE")

	// Accepted later, but booked earlier.
	f.accepted(t, shop2, map[string]any{"category_id": household})
	f.accepted(t, shop1, map[string]any{"category_id": groceries})

	// A third row from the shop, in a later import.
	f.upload(t, "", "Date;Description;Payer;Payee;Merchant;Amount\n"+
		"25/01/2026;COMPRA MERCADONA 25/01;Me;;MERCADONA;-12,00\n", "2488.00", "").AssertJSON(t, http.StatusCreated, &struct{}{})

	assertSuggests(t, f.rowsByDescription(t)["COMPRA MERCADONA 25/01"],
		suggestion{CategoryID: household, Source: "LEARNED"})
}

// A rebuild gives every row the same Category source and suggestions.
func TestCategorySourcesSurviveARebuild(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newLearningFixture(t, app, "alice")
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	f.accepted(t, shop1, map[string]any{"category_id": groceries})
	f.accepted(t, shop2, map[string]any{"category_id": groceries})

	before := f.rowsByDescription(t)

	app.Rebuild(t)

	after := f.rowsByDescription(t)
	if !sameJSON(t, after, before) {
		t.Errorf("after rebuild:\n  %+v\nbefore:\n  %+v", after, before)
	}

	assertSource(t, after[shop2], "LEARNED")
}
