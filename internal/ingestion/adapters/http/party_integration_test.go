//go:build integration

package http_test

import (
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// bankNames is an Imported transaction's or a parsed row's bank_names.
type bankNames struct {
	Payer    string `json:"payer"`
	Payee    string `json:"payee"`
	Merchant string `json:"merchant"`
}

// namedRow is an Imported transaction or a parsed row with its Party and
// the bank's names.
type namedRow struct {
	ImportedTransactionID string     `json:"imported_transaction_id"`
	TransactionID         string     `json:"transaction_id"`
	Description           string     `json:"description"`
	Party                 *string    `json:"party"`
	BankNames             *bankNames `json:"bank_names"`
}

// named maps a headed file with the bank's payer, payee and merchant
// columns.
func named() mapping {
	return withColumns(signed(), map[string]any{
		"payer":    map[string]any{"header": "Payer"},
		"payee":    map[string]any{"header": "Payee"},
		"merchant": map[string]any{"header": "Merchant"},
	})
}

// namedStatement has the rows of statement with the bank's names: the
// rent goes to the landlord, the salary comes from the employer, and the
// coffee is a card payment through a payment processor at a café. The
// last row has no names at all.
const namedStatement = "Date;Description;Payer;Payee;Merchant;Amount\n" +
	"01/01/2026;Rent; Me ;LANDLORD;;-1.000,00\n" +
	"15/01/2026;Salary;ACME LDA;Me;   ;3.000,00\n" +
	"20/01/2026;Coffee;Me;SUMUP *CAFE LUA;Cafe Lua;-10,50\n" +
	"03/02/2026;Fee;;;;0,00\n"

// wantNames is each row of namedStatement's Party and bank names, by
// description.
var wantNames = map[string]struct {
	party string
	names *bankNames
}{
	"Rent":   {"LANDLORD", &bankNames{Payer: "Me", Payee: "LANDLORD"}},
	"Salary": {"ACME LDA", &bankNames{Payer: "ACME LDA", Payee: "Me"}},
	"Coffee": {"Cafe Lua", &bankNames{Payer: "Me", Payee: "SUMUP *CAFE LUA", Merchant: "Cafe Lua"}},
	"Fee":    {"", nil},
}

func assertNamed(t *testing.T, rows []namedRow) {
	t.Helper()

	if len(rows) != len(wantNames) {
		t.Fatalf("rows = %+v, want %d", rows, len(wantNames))
	}

	for _, r := range rows {
		want := wantNames[r.Description]

		party := ""
		if r.Party != nil {
			party = *r.Party
		}

		if party != want.party || (r.Party != nil) != (want.party != "") {
			t.Errorf("%s: party = %q (set: %t), want %q", r.Description, party, r.Party != nil, want.party)
		}

		if (r.BankNames == nil) != (want.names == nil) || (r.BankNames != nil && *r.BankNames != *want.names) {
			t.Errorf("%s: bank_names = %+v, want %+v", r.Description, r.BankNames, want.names)
		}
	}
}

// newNamedFixture is an acceptFixture whose Connection reads the bank's
// names, with namedStatement confirmed: an Opening balance of 510.50.
func newNamedFixture(t *testing.T, app *apitest.App, subject string) acceptFixture {
	t.Helper()

	base := newFixture(t, app, subject)
	f := importFixture{fixture: base, connection: base.create(t, map[string]any{
		"name": "Statement file", "kind": "STATEMENT_FILE_IMPORT", "csv_mapping": named(),
	}).ConnectionID}
	f.confirm(t, namedStatement, "2500.00")

	pending := map[string]importedTransaction{}
	for _, i := range f.imported(t, "?state=PENDING").Items {
		pending[i.Description] = i
	}

	return acceptFixture{importFixture: f, pending: pending}
}

func (f acceptFixture) namedRows(t *testing.T) []namedRow {
	t.Helper()

	var p page[namedRow]
	f.app.Get(t, f.accountPath()+"/imported-transactions", f.token).AssertJSON(t, http.StatusOK, &p)

	return p.Items
}

// partyOf is the Party of the Ledger Transaction id. An Account's
// Transaction list doesn't show it, so it reverses the Transaction: the
// reversal has the same Party (ADR-0018).
func (f acceptFixture) partyOf(t *testing.T, id string) string {
	t.Helper()

	return f.reversed(t, id).Party
}

// The mapping test shows each row's bank names and the Party derived from
// them; a mapping without name columns shows neither (party-names stories
// 1-5).
func TestTestingAMappingShowsTheBankNamesAndTheParty(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t), "alice")

	var got struct {
		Rows []namedRow `json:"rows"`
	}
	f.testMapping(t, named(), namedStatement).AssertJSON(t, http.StatusOK, &got)
	assertNamed(t, got.Rows)

	got.Rows = nil
	f.testMapping(t, signed(), "Date;Description;Amount\n01/01/2026;Rent;-1.000,00\n").
		AssertJSON(t, http.StatusOK, &got)

	if len(got.Rows) != 1 || got.Rows[0].Party != nil || got.Rows[0].BankNames != nil {
		t.Errorf("rows = %+v, want one with neither a Party nor bank names", got.Rows)
	}
}

// Imported transactions keep the bank's names and show the derived Party:
// the payer on money in, the merchant on a card payment (party-names
// stories 2-4).
func TestImportedTransactionsShowTheBankNamesAndTheParty(t *testing.T) {
	t.Parallel()
	f := newNamedFixture(t, apitest.Start(t), "alice")

	assertNamed(t, f.namedRows(t))
}

// Accepting a row gives its Ledger Transaction the row's Party, with a
// Category or as a Transfer leg alone (party-names story 6).
func TestAcceptingGivesTheLedgerTheRowsParty(t *testing.T) {
	t.Parallel()
	f := newNamedFixture(t, apitest.Start(t), "alice")
	card := f.addStatementAccount(t, "Card", "CREDIT_CARD", "2026-01-01",
		"Date;Description;Amount\n02/01/2026;Payment;1.000,00\n", "1000.00")

	salary := f.accepted(t, "Salary", map[string]any{"category_id": f.createCategory(t, "Wages", "INCOME")})
	coffee := f.accepted(t, "Coffee", map[string]any{})
	rent := f.accepted(t, "Rent", map[string]any{"transfer_account_id": card.account})

	for _, tc := range []struct {
		name, id, want string
	}{
		{"salary", salary.TransactionID, "ACME LDA"},
		{"coffee", coffee.TransactionID, "Cafe Lua"},
		{"rent leg", rent.TransactionID, "LANDLORD"},
	} {
		if got := f.partyOf(t, tc.id); got != tc.want {
			t.Errorf("%s Transaction's party = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A pair Accept gives each leg its own row's Party (party-names story 6).
func TestPairAcceptingGivesEachLegItsRowsParty(t *testing.T) {
	t.Parallel()
	f := newNamedFixture(t, apitest.Start(t), "alice")
	card := f.addMappedStatementAccount(t, "Card", "CREDIT_CARD", "2026-01-01",
		withColumns(signed(), map[string]any{"payer": map[string]any{"header": "From"}}),
		"Date;Description;From;Amount\n02/01/2026;Payment;MAIN BANK;1.000,00\n", "1000.00")

	rent := f.accepted(t, "Rent", f.pair(card, "Payment"))

	if got := f.partyOf(t, rent.TransactionID); got != "LANDLORD" {
		t.Errorf("bank leg's party = %q, want LANDLORD", got)
	}

	legs := f.legsOf(t, card.account, "")
	if len(legs) != 1 {
		t.Fatalf("card legs = %+v, want one", legs)
	}

	if got := f.partyOf(t, legs[0].TransactionID); got != "MAIN BANK" {
		t.Errorf("card leg's party = %q, want MAIN BANK", got)
	}
}
