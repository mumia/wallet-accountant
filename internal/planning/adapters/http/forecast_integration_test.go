//go:build integration

package http_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

type forecastPoint struct {
	Date    string `json:"date"`
	Balance money  `json:"balance"`
}

type forecastPending struct {
	Count    int   `json:"count"`
	MoneyIn  money `json:"money_in"`
	MoneyOut money `json:"money_out"`
}

type accountForecast struct {
	AccountID string          `json:"account_id"`
	Currency  string          `json:"currency"`
	Balance   *money          `json:"balance"`
	Series    []forecastPoint `json:"series"`
	Lowest    *forecastPoint  `json:"lowest"`
	Pending   forecastPending `json:"pending"`
}

type forecast struct {
	From     string `json:"from"`
	Until    string `json:"until"`
	Currency string `json:"currency"`
	Total    struct {
		Series []forecastPoint `json:"series"`
		Lowest forecastPoint   `json:"lowest"`
	} `json:"total"`
	Accounts     []accountForecast `json:"accounts"`
	NotConverted []string          `json:"not_converted"`
}

func (f fixture) forecast(t *testing.T) forecast {
	t.Helper()

	var v forecast
	f.app.Get(t, f.path("/forecast"), f.token).AssertJSON(t, http.StatusOK, &v)

	return v
}

// account returns the Account's Forecast, or fails.
func (v forecast) account(t *testing.T, id string) accountForecast {
	t.Helper()

	for _, a := range v.Accounts {
		if a.AccountID == id {
			return a
		}
	}

	t.Fatalf("no Account %s in the Forecast", id)

	return accountForecast{}
}

// on returns the balance on the date in the series, or fails.
func on(t *testing.T, series []forecastPoint, date string) string {
	t.Helper()

	for _, p := range series {
		if p.Date == date {
			return amountOf(p.Balance)
		}
	}

	t.Fatalf("no point on %s", date)

	return ""
}

func assertBalances(t *testing.T, what string, series []forecastPoint, want map[string]string) {
	t.Helper()

	for date, balance := range want {
		if got := on(t, series, date); got != balance {
			t.Errorf("%s on %s = %s, want %s", what, date, got, balance)
		}
	}
}

// The Forecast starts from each Account's booked balance and moves it by
// the upcoming Occurrences, the overdue ones today, a Scheduled Transfer on
// both Accounts, and leaves out the Skipped and the suggested ones; the
// total adds up the Base-currency Accounts only (scheduled-transactions
// stories 20, 21).
func TestForecast(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	savings := f.addWallet(t, "Savings", "EUR")
	dollars := f.addWallet(t, "Dollars", "USD")
	card := f.addAccount(t, "Card", "CREDIT_CARD")
	rent := f.category(t, "Rent", "EXPENSE", "")
	salary := f.category(t, "Salary", "INCOME", "")

	// Rent, 80.00 ± 10.00 on the 1st from January: January is Skipped,
	// February is overdue and March is paid, so suggested.
	body := rentBody("Rent", f.wallet, rent)
	body["tolerance"] = eur("10.00")
	st := f.scheduled(t, body).ScheduledTransactionID
	f.app.Put(t, f.occurrencePath(st, "2026-01-01", "skip"), f.token, nil).AssertStatus(t, http.StatusOK)
	f.spend(t, f.wallet, map[string]any{"date": "2026-03-02", "amount": eur("-80.00"), "category_id": rent})

	f.scheduled(t, map[string]any{
		"name": "Salary", "account_id": f.wallet, "category_id": salary, "amount": eur("100.00"),
		"recurrence": map[string]any{"kind": "MONTHLY"}, "start_date": "2026-03-15",
	})
	f.scheduled(t, map[string]any{
		"name": "To savings", "account_id": f.wallet, "counterpart_account_id": savings, "amount": eur("-20.00"),
		"recurrence": map[string]any{"kind": "MONTHLY"}, "start_date": "2026-04-05",
	})
	f.scheduled(t, map[string]any{
		"name": "Card fee", "account_id": card, "category_id": rent, "amount": eur("-5.00"),
		"recurrence": map[string]any{"kind": "MONTHLY"}, "start_date": "2026-04-01",
	})

	v := f.forecast(t)

	if v.From != "2026-03-10" || v.Until != "2027-03-10" || v.Currency != "EUR" {
		t.Errorf("from %s until %s in %s", v.From, v.Until, v.Currency)
	}

	if got, want := len(v.Total.Series), 366; got != want {
		t.Errorf("total has %d points, want %d", got, want)
	}

	wallet := v.account(t, f.wallet)
	if wallet.Balance == nil || amountOf(*wallet.Balance) != "20.00" || wallet.Currency != "EUR" {
		t.Errorf("wallet's balance = %+v in %s, want 20.00 EUR", wallet.Balance, wallet.Currency)
	}

	assertBalances(t, "wallet", wallet.Series, map[string]string{
		"2026-03-10": "-60.00", "2026-03-14": "-60.00", "2026-03-15": "40.00", "2026-04-01": "-40.00",
		"2026-04-05": "-60.00", "2026-04-15": "40.00", "2027-03-10": "-60.00",
	})

	if l := wallet.Lowest; l == nil || l.Date != "2026-03-10" || amountOf(l.Balance) != "-60.00" {
		t.Errorf("wallet's lowest = %+v, want the first of equal lows, -60.00 today", l)
	}

	s := v.account(t, savings)
	assertBalances(t, "savings", s.Series, map[string]string{
		"2026-03-10": "100.00", "2026-04-04": "100.00", "2026-04-05": "120.00", "2027-03-10": "340.00",
	})

	d := v.account(t, dollars)
	if d.Currency != "USD" || len(d.Series) != 366 || on(t, d.Series, "2027-03-10") != "100.00" {
		t.Errorf("dollars = %s, %d points", d.Currency, len(d.Series))
	}

	c := v.account(t, card)
	if c.Balance != nil || len(c.Series) != 0 || c.Lowest != nil {
		t.Errorf("an Account awaiting its first import = %+v, want no balance and no series", c)
	}

	if !slices.Equal(v.NotConverted, []string{dollars}) {
		t.Errorf("not_converted = %v, want the dollars", v.NotConverted)
	}

	assertBalances(t, "total", v.Total.Series, map[string]string{
		"2026-03-10": "40.00", "2026-03-15": "140.00", "2026-04-01": "60.00", "2026-04-05": "60.00",
		"2027-03-10": "280.00",
	})

	if l := v.Total.Lowest; l.Date != "2026-03-10" || amountOf(l.Balance) != "40.00" {
		t.Errorf("total's lowest = %+v, want 40.00 today", l)
	}
}

// Each Account's Forecast notes its pending Imported transactions, which
// it leaves out until they are booked (scheduled-transactions story 22).
func TestForecastPendingNote(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	pending := f.importStatement(t)

	main := func(v forecast) accountForecast {
		for _, a := range v.Accounts {
			if a.AccountID != f.wallet {
				return a
			}
		}

		t.Fatal("no statement Account")

		return accountForecast{}
	}

	before := main(f.forecast(t))
	if p := before.Pending; p.Count != 2 || amountOf(p.MoneyIn) != "3000.00" || amountOf(p.MoneyOut) != "1000.00" {
		t.Errorf("pending = %+v, want 2 rows, 3000.00 in and 1000.00 out", p)
	}

	if before.Balance == nil || on(t, before.Series, "2026-03-10") != amountOf(*before.Balance) {
		t.Fatalf("statement Account = %+v, want a series from its balance", before.Balance)
	}

	f.accept(t, pending["Salary"], "")

	after := main(f.forecast(t))
	if p := after.Pending; p.Count != 1 || amountOf(p.MoneyIn) != "0.00" || amountOf(p.MoneyOut) != "1000.00" {
		t.Errorf("pending after Accepting the salary = %+v, want 1 row, 1000.00 out", p)
	}

	// The Opening balance is 500.00: the export balance less the rows.
	if amountOf(*before.Balance) != "500.00" || after.Balance == nil || amountOf(*after.Balance) != "3500.00" ||
		on(t, after.Series, "2026-03-10") != "3500.00" {
		t.Errorf("balance %s → %+v, want 500.00 → 3500.00 once the salary is booked", amountOf(*before.Balance),
			after.Balance)
	}

	if p := f.forecast(t).account(t, f.wallet).Pending; p.Count != 0 || amountOf(p.MoneyIn) != "0.00" {
		t.Errorf("wallet's pending = %+v, want none", p)
	}
}

// Another Household's Forecast reads as 404.
func TestForecastOfAnotherHousehold(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t, apitest.WithClock(march10))
	alice := newFixture(t, app, "alice")
	bob := newFixture(t, app, "bob")

	app.Get(t, alice.path("/forecast"), bob.token).AssertProblem(t, http.StatusNotFound, "about:blank")
}
