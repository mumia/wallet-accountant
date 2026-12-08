//go:build integration

package http_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

type money struct {
	Amount   json.Number `json:"amount"`
	Currency string      `json:"currency"`
}

type budgetChange struct {
	FromMonth string `json:"from_month"`
	Period    string `json:"period"`
	Amount    *money `json:"amount"`
}

type budgetOverride struct {
	Month  string `json:"month"`
	Amount money  `json:"amount"`
}

type budget struct {
	CategoryID string           `json:"category_id"`
	Changes    []budgetChange   `json:"changes"`
	Overrides  []budgetOverride `json:"overrides"`
}

type budgetChanged struct {
	Budget           budget           `json:"budget"`
	DroppedOverrides []budgetOverride `json:"dropped_overrides"`
}

type node struct {
	CategoryID string `json:"category_id"`
	Name       string `json:"name"`
	Actual     money  `json:"actual"`
	Children   []node `json:"children"`
}

type root struct {
	CategoryID string  `json:"category_id"`
	Name       string  `json:"name"`
	Period     *string `json:"period"`
	Planned    *money  `json:"planned"`
	Overridden bool    `json:"overridden"`
	Actual     money   `json:"actual"`
	Remaining  *money  `json:"remaining"`
	Children   []node  `json:"children"`
}

type side struct {
	PlannedTotal money  `json:"planned_total"`
	ActualTotal  money  `json:"actual_total"`
	Categories   []root `json:"categories"`
}

type flow struct {
	MoneyIn  money `json:"money_in"`
	MoneyOut money `json:"money_out"`
}

type notConverted struct {
	Currency string `json:"currency"`
	flow
}

type monthView struct {
	Month         string         `json:"month"`
	Currency      string         `json:"currency"`
	Income        side           `json:"income"`
	Expense       side           `json:"expense"`
	PlannedNet    money          `json:"planned_net"`
	ActualNet     money          `json:"actual_net"`
	Uncategorised flow           `json:"uncategorised"`
	NotConverted  []notConverted `json:"not_converted"`
}

type yearView struct {
	Year          int            `json:"year"`
	Currency      string         `json:"currency"`
	Income        side           `json:"income"`
	Expense       side           `json:"expense"`
	PlannedNet    money          `json:"planned_net"`
	ActualNet     money          `json:"actual_net"`
	Uncategorised flow           `json:"uncategorised"`
	NotConverted  []notConverted `json:"not_converted"`
}

// root returns the root Category named name on the side, or fails.
func (s side) root(t *testing.T, name string) root {
	t.Helper()

	for _, r := range s.Categories {
		if r.Name == name {
			return r
		}
	}

	t.Fatalf("no root %q among %+v", name, s.Categories)

	return root{}
}

// has reports whether a root named name is on the side.
func (s side) has(name string) bool {
	for _, r := range s.Categories {
		if r.Name == name {
			return true
		}
	}

	return false
}

func eur(amount string) map[string]any {
	return map[string]any{"amount": json.Number(amount), "currency": "EUR"}
}

// march10 is "today", so January and February have ended and cash can be
// recorded in any month up to March 2026.
func march10() time.Time { return time.Date(2026, time.March, 10, 9, 0, 0, 0, time.UTC) }

// fixture is a member's EUR Household with a cash wallet started on
// 2026-01-01.
type fixture struct {
	app       *apitest.App
	realm     apitest.Realm
	token     string
	household string
	wallet    string
}

func newFixture(t *testing.T, app *apitest.App, subject string) fixture {
	t.Helper()

	return newFixtureIn(t, app, app.DefaultRealm(), subject)
}

// newFixtureIn is newFixture in the Realm.
func newFixtureIn(t *testing.T, app *apitest.App, realm apitest.Realm, subject string) fixture {
	t.Helper()

	token := app.RegisterIn(t, realm, "https://issuer.example", subject)

	var household struct {
		HouseholdID string `json:"household_id"`
	}

	app.Post(t, realm.Path+"/households", token, map[string]string{"name": "Home", "base_currency": "EUR"}).
		AssertJSON(t, http.StatusCreated, &household)

	f := fixture{app: app, realm: realm, token: token, household: household.HouseholdID}
	f.wallet = f.addWallet(t, "Wallet", "EUR")

	return f
}

func (f fixture) path(p string) string { return f.realm.Path + "/households/" + f.household + p }

func (f fixture) addWallet(t *testing.T, name, currency string) string {
	t.Helper()

	count := map[string]any{"amount": json.Number("100.00"), "currency": currency}

	var account struct {
		AccountID string `json:"account_id"`
	}

	f.app.Post(t, f.path("/accounts"), f.token, map[string]any{
		"name": name, "kind": "CASH", "currency": currency, "start_date": "2026-01-01",
		"opening_count": count, "opening_count_confirmation": count,
	}).AssertJSON(t, http.StatusCreated, &account)

	return account.AccountID
}

// category creates a root Category of the kind, or a sub-Category under
// parent when kind is empty.
func (f fixture) category(t *testing.T, name, kind, parent string) string {
	t.Helper()

	body := map[string]any{"name": name}
	if kind != "" {
		body["kind"] = kind
	}

	if parent != "" {
		body["parent_id"] = parent
	}

	var c struct {
		CategoryID string `json:"category_id"`
	}

	f.app.Post(t, f.path("/categories"), f.token, body).AssertJSON(t, http.StatusCreated, &c)

	return c.CategoryID
}

// internal returns the ID of the Internal Category named name.
func (f fixture) internal(t *testing.T, name string) string {
	t.Helper()

	var tree struct {
		Items []struct {
			CategoryID string `json:"category_id"`
			Name       string `json:"name"`
		} `json:"items"`
	}

	f.app.Get(t, f.path("/categories"), f.token).AssertJSON(t, http.StatusOK, &tree)

	for _, c := range tree.Items {
		if c.Name == name {
			return c.CategoryID
		}
	}

	t.Fatalf("no Category %q", name)

	return ""
}

// cash records a cash Transaction on the account; category may be empty.
func (f fixture) cash(t *testing.T, account, date string, amount map[string]any, category string) string {
	t.Helper()

	body := map[string]any{"date": date, "amount": amount, "description": "Cash " + date}
	if category != "" {
		body["category_id"] = category
	}

	var tx struct {
		TransactionID string `json:"transaction_id"`
	}

	f.app.Post(t, f.path("/accounts/"+account+"/transactions"), f.token, body).AssertJSON(t, http.StatusCreated, &tx)

	return tx.TransactionID
}

// month drains the deferred handlers and returns the month view.
func (f fixture) month(t *testing.T, m string) monthView {
	t.Helper()

	f.app.Drain(t)

	var v monthView
	f.app.Get(t, f.path("/budget-months/"+m), f.token).AssertJSON(t, http.StatusOK, &v)

	return v
}

// year drains the deferred handlers and returns the year view.
func (f fixture) year(t *testing.T, y string) yearView {
	t.Helper()

	f.app.Drain(t)

	var v yearView
	f.app.Get(t, f.path("/budget-years/"+y), f.token).AssertJSON(t, http.StatusOK, &v)

	return v
}

func (f fixture) changeBudget(t *testing.T, category string, body map[string]any) *apitest.Response {
	t.Helper()

	return f.app.Post(t, f.path("/budgets/"+category+"/changes"), f.token, body)
}

func (f fixture) changed(t *testing.T, category string, body map[string]any) budgetChanged {
	t.Helper()

	var c budgetChanged
	f.changeBudget(t, category, body).AssertJSON(t, http.StatusOK, &c)

	return c
}

func (f fixture) setOverride(t *testing.T, category, month, amount string) *apitest.Response {
	t.Helper()

	return f.app.Put(t, f.path("/budgets/"+category+"/overrides/"+month), f.token,
		map[string]any{"amount": eur(amount)})
}

func (f fixture) clearOverride(t *testing.T, category, month string) *apitest.Response {
	t.Helper()

	return f.app.Do(t, http.MethodDelete, f.path("/budgets/"+category+"/overrides/"+month), f.token, nil)
}

func monthly(from, amount string) map[string]any {
	return map[string]any{"from_month": from, "period": "MONTHLY", "amount": eur(amount)}
}

func yearly(from, amount string) map[string]any {
	return map[string]any{"from_month": from, "period": "YEARLY", "amount": eur(amount)}
}

func ending(from string) map[string]any {
	return map[string]any{"from_month": from, "period": "MONTHLY"}
}

func (f fixture) getBudget(t *testing.T, category string) budget {
	t.Helper()

	var b budget
	f.app.Get(t, f.path("/budgets/"+category), f.token).AssertJSON(t, http.StatusOK, &b)

	return b
}

// statement is a file for the signed mapping: an Opening balance row before
// the start date, Rent (2026-01-01, -1000.00) and Salary (2026-01-15,
// 3000.00).
const statement = "Date;Description;Amount\n" +
	"31/12/2025;Before the start date;-99,99\n" +
	"01/01/2026;Rent;-1.000,00\n" +
	"15/01/2026;Salary;3.000,00\n"

// importStatement adds a bank Account with a Connection, imports the
// statement, and returns its pending rows' IDs by description.
func (f fixture) importStatement(t *testing.T) map[string]string {
	t.Helper()

	var account struct {
		AccountID string `json:"account_id"`
	}

	f.app.Post(t, f.path("/accounts"), f.token, map[string]string{
		"name": "Main", "kind": "BANK_ACCOUNT", "currency": "EUR", "start_date": "2026-01-01",
	}).AssertJSON(t, http.StatusCreated, &account)

	var connection struct {
		ConnectionID string `json:"connection_id"`
	}

	f.app.Post(t, f.path("/accounts/"+account.AccountID+"/connections"), f.token, map[string]any{
		"name": "Statement file", "kind": "STATEMENT_FILE_IMPORT", "csv_mapping": map[string]any{
			"encoding": "UTF_8", "delimiter": ";", "has_header_row": true, "skip_leading_lines": 0,
			"skip_trailing_lines": 0, "date_format": "DD/MM/YYYY", "decimal_separator": ",",
			"thousands_separator": ".", "amount_layout": "SIGNED", "positive_amount_means": "MONEY_IN",
			"columns": map[string]any{
				"booking_date": map[string]any{"header": "Date"},
				"description":  map[string]any{"header": "Description"},
				"amount":       map[string]any{"header": "Amount"},
			},
		},
	}).AssertJSON(t, http.StatusCreated, &connection)

	imports := f.path("/connections/" + connection.ConnectionID + "/statement-imports")
	form := func(fields map[string]string) apitest.Form {
		return apitest.Form{Fields: fields, FileName: "statement.csv", File: []byte(statement)}
	}

	var preview struct {
		PreviewID string `json:"preview_id"`
	}

	f.app.PostForm(t, imports+"/previews", f.token, "", form(map[string]string{
		"export_balance": "2500.00", "export_balance_confirmation": "2500.00",
	})).AssertJSON(t, http.StatusOK, &preview)

	f.app.PostForm(t, imports, f.token, "", form(map[string]string{
		"export_balance": "2500.00", "preview_id": preview.PreviewID,
	})).AssertStatus(t, http.StatusCreated)

	var rows struct {
		Items []struct {
			ImportedTransactionID string `json:"imported_transaction_id"`
			Description           string `json:"description"`
		} `json:"items"`
	}

	f.app.Get(t, f.path("/accounts/"+account.AccountID+"/imported-transactions?state=PENDING"), f.token).
		AssertJSON(t, http.StatusOK, &rows)

	pending := map[string]string{}
	for _, r := range rows.Items {
		pending[r.Description] = r.ImportedTransactionID
	}

	return pending
}

// accept Accepts the pending row, with the Category unless it is empty.
func (f fixture) accept(t *testing.T, row, category string) {
	t.Helper()

	body := map[string]any{}
	if category != "" {
		body["category_id"] = category
	}

	f.app.Post(t, f.path("/imported-transactions/"+row+"/accept"), f.token, body).AssertStatus(t, http.StatusOK)
}
