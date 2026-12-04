//go:build integration

package http_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

type recurrenceOut struct {
	Kind       string `json:"kind"`
	Interval   int    `json:"interval"`
	DayOfMonth int    `json:"day_of_month"`
}

type scheduledTerm struct {
	FromDate             string        `json:"from_date"`
	CategoryID           string        `json:"category_id"`
	CounterpartAccountID string        `json:"counterpart_account_id"`
	Party                string        `json:"party"`
	Amount               money         `json:"amount"`
	Tolerance            money         `json:"tolerance"`
	Recurrence           recurrenceOut `json:"recurrence"`
}

type scheduled struct {
	ScheduledTransactionID string          `json:"scheduled_transaction_id"`
	Name                   string          `json:"name"`
	AccountID              string          `json:"account_id"`
	MatchingWindowDays     int             `json:"matching_window_days"`
	EndDate                string          `json:"end_date"`
	Terms                  []scheduledTerm `json:"terms"`
	NextOccurrence         string          `json:"next_occurrence"`
}

type occurrence struct {
	ScheduledTransactionID string `json:"scheduled_transaction_id"`
	Name                   string `json:"name"`
	AccountID              string `json:"account_id"`
	CounterpartAccountID   string `json:"counterpart_account_id"`
	Date                   string `json:"date"`
	ExpectedAmount         money  `json:"expected_amount"`
	Tolerance              money  `json:"tolerance"`
	State                  string `json:"state"`
}

// salaryBody is 3000.00 a month on the 25th into the account for the
// Category, from 2026-01-25.
func salaryBody(account, category string) map[string]any {
	return map[string]any{
		"name": " Salary ", "account_id": account, "category_id": category, "party": " ACME ",
		"amount": eur("3000.00"), "recurrence": map[string]any{"kind": "MONTHLY"}, "start_date": "2026-01-25",
	}
}

func (f fixture) createScheduled(t *testing.T, body map[string]any) *apitest.Response {
	t.Helper()

	return f.app.Post(t, f.path("/scheduled-transactions"), f.token, body)
}

func (f fixture) scheduled(t *testing.T, body map[string]any) scheduled {
	t.Helper()

	var st scheduled
	f.createScheduled(t, body).AssertJSON(t, http.StatusCreated, &st)

	return st
}

func (f fixture) getScheduled(t *testing.T, id string) scheduled {
	t.Helper()

	var st scheduled
	f.app.Get(t, f.path("/scheduled-transactions/"+id), f.token).AssertJSON(t, http.StatusOK, &st)

	return st
}

func (f fixture) occurrences(t *testing.T, id, from, until string) []occurrence {
	t.Helper()

	var list struct {
		Items []occurrence `json:"items"`
	}

	f.app.Get(t, f.path("/scheduled-transactions/"+id+"/occurrences?from="+from+"&until="+until), f.token).
		AssertJSON(t, http.StatusOK, &list)

	return list.Items
}

// datesAndStates lists the Occurrences as "date state amount".
func datesAndStates(os []occurrence) []string {
	out := make([]string, 0, len(os))
	for _, o := range os {
		out = append(out, o.Date+" "+o.State+" "+amountOf(o.ExpectedAmount))
	}

	return out
}

// assertRefused checks the response is the 422 problem with the reason.
func assertRefused(t *testing.T, r *apitest.Response, problemType, reason string) {
	t.Helper()

	r.AssertProblem(t, http.StatusUnprocessableEntity, problemType)

	var p struct {
		Reason string `json:"reason"`
	}

	if err := json.Unmarshal(r.Body, &p); err != nil {
		t.Fatal(err)
	}

	if p.Reason != reason {
		t.Errorf("reason = %q, want %q", p.Reason, reason)
	}
}

// A monthly salary is recorded with its first term, read back with its
// next Occurrence, and its Occurrences listed with their date-derived
// states (scheduled-transactions stories 1, 18).
func TestCreatingAndReadingAScheduledTransaction(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	salary := f.category(t, "Salary", "INCOME", "")

	st := f.scheduled(t, salaryBody(f.wallet, salary))

	if st.ScheduledTransactionID == "" || st.Name != "Salary" || st.AccountID != f.wallet || st.MatchingWindowDays != 5 ||
		st.EndDate != "" || st.NextOccurrence != "2026-03-25" || len(st.Terms) != 1 {
		t.Fatalf("created = %+v", st)
	}

	term := st.Terms[0]
	if term.FromDate != "2026-01-25" || term.CategoryID != salary || term.Party != "ACME" ||
		amountOf(term.Amount) != "3000.00" || amountOf(term.Tolerance) != "0.00" ||
		term.Recurrence != (recurrenceOut{Kind: "MONTHLY", Interval: 1, DayOfMonth: 25}) {
		t.Errorf("term = %+v", term)
	}

	if got := f.getScheduled(t, st.ScheduledTransactionID); got.Name != "Salary" || got.NextOccurrence != "2026-03-25" {
		t.Errorf("read = %+v", got)
	}

	got := datesAndStates(f.occurrences(t, st.ScheduledTransactionID, "2026-01-01", "2026-04-30"))
	want := []string{
		"2026-01-25 OVERDUE 3000.00", "2026-02-25 OVERDUE 3000.00", "2026-03-25 UPCOMING 3000.00",
		"2026-04-25 UPCOMING 3000.00",
	}

	if !slices.Equal(got, want) {
		t.Errorf("occurrences = %v, want %v", got, want)
	}

	// Due up to N days after its date, then Overdue (today is 2026-03-10).
	rent := f.category(t, "Rent", "EXPENSE", "")
	due := f.scheduled(t, map[string]any{
		"name": "Rent", "account_id": f.wallet, "category_id": rent, "amount": eur("-800.00"),
		"tolerance": eur("10.00"), "recurrence": map[string]any{"kind": "WEEKLY"}, "start_date": "2026-02-24",
		"occurrences": 3, "matching_window_days": 7,
	})

	if due.EndDate != "2026-03-10" || due.MatchingWindowDays != 7 || due.NextOccurrence != "2026-03-10" {
		t.Errorf("weekly rent = %+v, want it ending after 3 weeks", due)
	}

	got = datesAndStates(f.occurrences(t, due.ScheduledTransactionID, "2026-01-01", "2026-12-31"))
	if want := []string{
		"2026-02-24 OVERDUE -800.00", "2026-03-03 DUE -800.00", "2026-03-10 DUE -800.00",
	}; !slices.Equal(got, want) {
		t.Errorf("occurrences = %v, want %v", got, want)
	}

	f.app.Get(t, f.path("/scheduled-transactions/"+st.ScheduledTransactionID+"/occurrences?from=2026-01-01&until=2028-01-02"),
		f.token).AssertProblem(t, http.StatusBadRequest, "about:blank")
	f.app.Get(t, f.path("/scheduled-transactions/"+st.ScheduledTransactionID+"/occurrences?from=2026-02-01&until=2026-01-31"),
		f.token).AssertProblem(t, http.StatusBadRequest, "about:blank")

	// Folds rebuild to what was recorded.
	f.app.Rebuild(t)

	if again := f.getScheduled(t, st.ScheduledTransactionID); again.NextOccurrence != "2026-03-25" ||
		len(again.Terms) != 1 || again.Terms[0].Party != "ACME" {
		t.Errorf("rebuilt = %+v", again)
	}
}

func TestScheduledTransactionValidation(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	salary := f.category(t, "Salary", "INCOME", "")
	usd := f.addWallet(t, "Dollars", "USD")
	unknown := "019a8b2c-0000-7000-8000-00000000dead"

	with := func(changes map[string]any) map[string]any {
		body := salaryBody(f.wallet, salary)
		for k, v := range changes {
			if v == nil {
				delete(body, k)
			} else {
				body[k] = v
			}
		}

		return body
	}

	const invalid = "/problems/invalid-scheduled-transaction"

	refused := map[string]struct {
		body    map[string]any
		problem string
		reason  string
	}{
		"a blank name":           {with(map[string]any{"name": "   "}), invalid, "BLANK_NAME"},
		"a zero amount":          {with(map[string]any{"amount": eur("0.00")}), invalid, "ZERO_AMOUNT"},
		"another currency":       {with(map[string]any{"account_id": usd}), invalid, "INVALID_AMOUNT"},
		"too many decimals":      {with(map[string]any{"amount": eur("3000.001")}), invalid, "INVALID_AMOUNT"},
		"a negative tolerance":   {with(map[string]any{"tolerance": eur("-1.00")}), invalid, "INVALID_TOLERANCE"},
		"no Category":            {with(map[string]any{"category_id": nil}), invalid, "NO_CATEGORY_OR_TRANSFER"},
		"a Category and Account": {with(map[string]any{"counterpart_account_id": usd}), invalid, "CATEGORY_AND_TRANSFER"},
		"money out for Income":   {with(map[string]any{"amount": eur("-3000.00")}), invalid, "DIRECTION_MISMATCH"},
		"an interval of 100": {
			with(map[string]any{"recurrence": map[string]any{"kind": "MONTHLY", "interval": 100}}), invalid,
			"INVALID_RECURRENCE",
		},
		"a day of 32": {
			with(map[string]any{"recurrence": map[string]any{"kind": "MONTHLY", "day_of_month": 32}}), invalid,
			"INVALID_RECURRENCE",
		},
		"an unknown kind": {
			with(map[string]any{"recurrence": map[string]any{"kind": "DAILY"}}), invalid, "INVALID_RECURRENCE",
		},
		"a yearly interval": {
			with(map[string]any{"recurrence": map[string]any{"kind": "YEARLY", "interval": 2}}), invalid,
			"INVALID_RECURRENCE",
		},
		"an end before the start": {with(map[string]any{"end_date": "2026-01-24"}), invalid, "END_BEFORE_START"},
		"an end and a count": {
			with(map[string]any{"end_date": "2026-12-31", "occurrences": 3}), invalid, "END_AND_COUNT",
		},
		"another Household's Account": {with(map[string]any{"account_id": unknown}), "/problems/invalid-account", ""},
		"an unknown Category":         {with(map[string]any{"category_id": unknown}), "/problems/invalid-category", ""},
		"an Internal Category": {
			with(map[string]any{"category_id": f.internal(t, "Uncategorised")}), "/problems/internal-category", "",
		},
	}

	for name, tt := range refused {
		t.Run(name, func(t *testing.T) {
			assertRefused(t, f.createScheduled(t, tt.body), tt.problem, tt.reason)
		})
	}

	// An Expense Category with money in.
	rent := f.category(t, "Rent", "EXPENSE", "")
	assertRefused(t, f.createScheduled(t, with(map[string]any{"category_id": rent})), invalid, "DIRECTION_MISMATCH")

	for name, body := range map[string]map[string]any{
		"0 occurrences":    with(map[string]any{"occurrences": 0}),
		"1000 occurrences": with(map[string]any{"occurrences": 1000}),
		"a window of 32":   with(map[string]any{"matching_window_days": 32}),
		"an empty name":    with(map[string]any{"name": ""}),
	} {
		t.Run(name, func(t *testing.T) {
			f.createScheduled(t, body).AssertProblem(t, http.StatusBadRequest, "about:blank")
		})
	}
}

// A change from a date onward keeps the Occurrences before it, and
// re-anchors the recurrence (scheduled-transactions story 9).
func TestChangingAScheduledTransactionFromADate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	salary := f.category(t, "Salary", "INCOME", "")
	st := f.scheduled(t, salaryBody(f.wallet, salary))
	changes := f.path("/scheduled-transactions/" + st.ScheduledTransactionID + "/changes")

	raise := map[string]any{
		"from_date": "2026-04-25", "category_id": salary, "party": "ACME", "amount": eur("3200.00"),
		"tolerance": eur("50.00"), "recurrence": map[string]any{"kind": "MONTHLY"},
	}

	var changed scheduled
	f.app.Post(t, changes, f.token, raise).AssertJSON(t, http.StatusOK, &changed)

	if len(changed.Terms) != 2 || changed.Terms[1].FromDate != "2026-04-25" || amountOf(changed.Terms[1].Tolerance) != "50.00" {
		t.Fatalf("changed = %+v", changed)
	}

	got := datesAndStates(f.occurrences(t, st.ScheduledTransactionID, "2026-02-01", "2026-05-31"))
	if want := []string{
		"2026-02-25 OVERDUE 3000.00", "2026-03-25 UPCOMING 3000.00", "2026-04-25 UPCOMING 3200.00",
		"2026-05-25 UPCOMING 3200.00",
	}; !slices.Equal(got, want) {
		t.Errorf("occurrences = %v, want %v", got, want)
	}

	// The same change again records nothing.
	before := f.app.EventCount(t)
	f.app.Post(t, changes, f.token, raise).AssertStatus(t, http.StatusOK)

	if after := f.app.EventCount(t); after != before {
		t.Errorf("the same change again recorded %d events", after-before)
	}

	// An earlier change replaces the later term, and re-anchors on its date.
	earlier := map[string]any{
		"from_date": "2026-03-01", "category_id": salary, "amount": eur("3100.00"),
		"recurrence": map[string]any{"kind": "MONTHLY"},
	}
	changed = scheduled{}
	f.app.Post(t, changes, f.token, earlier).AssertJSON(t, http.StatusOK, &changed)

	if len(changed.Terms) != 2 || changed.Terms[1].Party != "" || changed.Terms[1].Recurrence.DayOfMonth != 1 {
		t.Errorf("changed = %+v, want the first term and the 3100.00 on the 1st", changed)
	}

	got = datesAndStates(f.occurrences(t, st.ScheduledTransactionID, "2026-02-01", "2026-05-31"))
	if want := []string{
		"2026-02-25 OVERDUE 3000.00", "2026-03-01 OVERDUE 3100.00", "2026-04-01 UPCOMING 3100.00",
		"2026-05-01 UPCOMING 3100.00",
	}; !slices.Equal(got, want) {
		t.Errorf("occurrences = %v, want %v", got, want)
	}

	// Not before the start date, and checked as on create.
	early := map[string]any{
		"from_date": "2026-01-24", "category_id": salary, "amount": eur("3100.00"),
		"recurrence": map[string]any{"kind": "MONTHLY"},
	}
	assertRefused(t, f.app.Post(t, changes, f.token, early), "/problems/invalid-scheduled-transaction", "INVALID_RECURRENCE")

	early["from_date"], early["amount"] = "2026-05-01", eur("-1.00")
	assertRefused(t, f.app.Post(t, changes, f.token, early), "/problems/invalid-scheduled-transaction", "DIRECTION_MISMATCH")
}

// Ending sets an end date, which can be removed again; deleting hides the
// Scheduled transaction (scheduled-transactions stories 8, 12).
func TestEndingAndDeletingAScheduledTransaction(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	salary := f.category(t, "Salary", "INCOME", "")
	st := f.scheduled(t, salaryBody(f.wallet, salary))
	path := f.path("/scheduled-transactions/" + st.ScheduledTransactionID)

	var updated scheduled
	f.app.Patch(t, path, f.token, map[string]any{"name": "Pay", "end_date": "2026-03-20", "matching_window_days": 0}).
		AssertJSON(t, http.StatusOK, &updated)

	if updated.Name != "Pay" || updated.EndDate != "2026-03-20" || updated.MatchingWindowDays != 0 ||
		updated.NextOccurrence != "" {
		t.Errorf("updated = %+v, want ended with no next Occurrence", updated)
	}

	if got := datesAndStates(f.occurrences(t, st.ScheduledTransactionID, "2026-01-01", "2026-12-31")); len(got) != 2 {
		t.Errorf("occurrences = %v, want January and February only", got)
	}

	// Leaving end_date out keeps it; null removes it.
	updated = scheduled{}
	f.app.Patch(t, path, f.token, map[string]any{"name": "Salary"}).AssertJSON(t, http.StatusOK, &updated)

	if updated.EndDate != "2026-03-20" {
		t.Errorf("updated = %+v, want the end kept", updated)
	}

	updated = scheduled{}
	f.app.Patch(t, path, f.token, map[string]any{"end_date": nil}).AssertJSON(t, http.StatusOK, &updated)

	if updated.EndDate != "" || updated.NextOccurrence != "2026-03-25" {
		t.Errorf("updated = %+v, want no end", updated)
	}

	assertRefused(t, f.app.Patch(t, path, f.token, map[string]any{"end_date": "2026-01-01"}),
		"/problems/invalid-scheduled-transaction", "END_BEFORE_START")
	assertRefused(t, f.app.Patch(t, path, f.token, map[string]any{"name": "  "}),
		"/problems/invalid-scheduled-transaction", "BLANK_NAME")

	// Delete: no longer listed, and reads as 404.
	f.app.Do(t, http.MethodDelete, path, f.token, nil).AssertStatus(t, http.StatusNoContent)
	f.app.Get(t, path, f.token).AssertProblem(t, http.StatusNotFound, "about:blank")
	f.app.Get(t, path+"/occurrences?from=2026-01-01&until=2026-12-31", f.token).
		AssertProblem(t, http.StatusNotFound, "about:blank")
	f.app.Patch(t, path, f.token, map[string]any{"name": "Again"}).AssertProblem(t, http.StatusNotFound, "about:blank")
	f.app.Do(t, http.MethodDelete, path, f.token, nil).AssertProblem(t, http.StatusNotFound, "about:blank")

	var page struct {
		Items []scheduled `json:"items"`
	}

	f.app.Get(t, f.path("/scheduled-transactions"), f.token).AssertJSON(t, http.StatusOK, &page)

	if len(page.Items) != 0 {
		t.Errorf("listed = %+v, want none", page.Items)
	}
}

func TestListingScheduledTransactions(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	salary := f.category(t, "Salary", "INCOME", "")
	other := f.addWallet(t, "Other", "EUR")

	named := func(name, account string) string {
		body := salaryBody(account, salary)
		body["name"] = name

		return f.scheduled(t, body).ScheduledTransactionID
	}

	bonus := named("bonus", f.wallet)
	allowance := named("Allowance", other)
	cash := named("Cash", f.wallet)

	type page struct {
		Items      []scheduled `json:"items"`
		NextCursor string      `json:"next_cursor"`
	}

	ids := func(p page) []string {
		out := make([]string, 0, len(p.Items))
		for _, st := range p.Items {
			out = append(out, st.ScheduledTransactionID)
		}

		return out
	}

	var first, second, filtered page
	f.app.Get(t, f.path("/scheduled-transactions?limit=2"), f.token).AssertJSON(t, http.StatusOK, &first)

	if got := ids(first); !slices.Equal(got, []string{allowance, bonus}) || first.NextCursor == "" ||
		first.Items[0].NextOccurrence != "2026-03-25" {
		t.Fatalf("first page = %+v, want Allowance and bonus, by name ignoring case", first)
	}

	f.app.Get(t, f.path("/scheduled-transactions?limit=2&cursor="+first.NextCursor), f.token).
		AssertJSON(t, http.StatusOK, &second)

	if got := ids(second); !slices.Equal(got, []string{cash}) || second.NextCursor != "" {
		t.Errorf("second page = %+v, want Cash alone", second)
	}

	f.app.Get(t, f.path("/scheduled-transactions?account_id="+f.wallet), f.token).AssertJSON(t, http.StatusOK, &filtered)

	if got := ids(filtered); !slices.Equal(got, []string{bonus, cash}) {
		t.Errorf("on the wallet = %v, want bonus and Cash", got)
	}

	f.app.Get(t, f.path("/scheduled-transactions?cursor=nope"), f.token).
		AssertProblem(t, http.StatusBadRequest, "/problems/invalid-cursor")
}

// Another Household's Account or Scheduled transaction is never seen.
func TestAnotherHouseholdsScheduledTransactions(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t, apitest.WithClock(march10))
	alice := newFixture(t, app, "alice")
	bob := newFixture(t, app, "bob")
	salary := alice.category(t, "Salary", "INCOME", "")
	bobs := bob.category(t, "Salary", "INCOME", "")
	st := alice.scheduled(t, salaryBody(alice.wallet, salary))

	path := bob.path("/scheduled-transactions/" + st.ScheduledTransactionID)
	bob.app.Get(t, path, bob.token).AssertProblem(t, http.StatusNotFound, "about:blank")
	bob.app.Patch(t, path, bob.token, map[string]any{"name": "Mine"}).AssertProblem(t, http.StatusNotFound, "about:blank")
	bob.app.Do(t, http.MethodDelete, path, bob.token, nil).AssertProblem(t, http.StatusNotFound, "about:blank")
	bob.app.Post(t, path+"/changes", bob.token, map[string]any{
		"from_date": "2026-04-25", "category_id": bobs, "amount": eur("1.00"), "recurrence": map[string]any{"kind": "ONCE"},
	}).AssertProblem(t, http.StatusNotFound, "about:blank")

	// Alice's path in Bob's Household is 404 for Bob's token too.
	bob.app.Get(t, alice.path("/scheduled-transactions/"+st.ScheduledTransactionID), bob.token).
		AssertProblem(t, http.StatusNotFound, "about:blank")

	assertRefused(t, bob.createScheduled(t, salaryBody(alice.wallet, bobs)), "/problems/invalid-account", "")

	var page struct {
		Items []scheduled `json:"items"`
	}

	bob.app.Get(t, bob.path("/scheduled-transactions"), bob.token).AssertJSON(t, http.StatusOK, &page)

	if len(page.Items) != 0 {
		t.Errorf("Bob lists %+v", page.Items)
	}
}

func TestCreatingAScheduledTransactionWithItsIdempotencyKeyCreatesItOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	salary := f.category(t, "Salary", "INCOME", "")

	var first, second scheduled
	f.app.PostWithKey(t, f.path("/scheduled-transactions"), f.token, "salary-1", salaryBody(f.wallet, salary)).
		AssertJSON(t, http.StatusCreated, &first)
	f.app.PostWithKey(t, f.path("/scheduled-transactions"), f.token, "salary-1", salaryBody(f.wallet, salary)).
		AssertJSON(t, http.StatusCreated, &second)

	if first.ScheduledTransactionID != second.ScheduledTransactionID {
		t.Errorf("created %s and %s, want one", first.ScheduledTransactionID, second.ScheduledTransactionID)
	}
}

// addAccount adds a statement Account of the kind, in EUR, started on
// 2026-01-01.
func (f fixture) addAccount(t *testing.T, name, kind string) string {
	t.Helper()

	var account struct {
		AccountID string `json:"account_id"`
	}

	f.app.Post(t, f.path("/accounts"), f.token, map[string]any{
		"name": name, "kind": kind, "currency": "EUR", "start_date": "2026-01-01",
	}).AssertJSON(t, http.StatusCreated, &account)

	return account.AccountID
}

// toSavingsBody is 500.00 a month on the 1st from the account to the
// Counterpart Account, from 2026-02-01.
func toSavingsBody(account, counterpart string) map[string]any {
	return map[string]any{
		"name": "Savings", "account_id": account, "counterpart_account_id": counterpart, "amount": eur("-500.00"),
		"recurrence": map[string]any{"kind": "MONTHLY"}, "start_date": "2026-02-01",
	}
}

// listedOn lists the IDs of the Scheduled transactions on the Account, or
// with it as their Counterpart Account.
func (f fixture) listedOn(t *testing.T, account string) []string {
	t.Helper()

	var page struct {
		Items []scheduled `json:"items"`
	}

	f.app.Get(t, f.path("/scheduled-transactions?account_id="+account), f.token).AssertJSON(t, http.StatusOK, &page)

	out := make([]string, 0, len(page.Items))
	for _, st := range page.Items {
		out = append(out, st.ScheduledTransactionID)
	}

	return out
}

// A monthly Transfer to savings names its Counterpart Account, and is
// listed under both Accounts (scheduled-transactions story 7).
func TestCreatingAScheduledTransfer(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	savings := f.addWallet(t, "Savings", "EUR")

	st := f.scheduled(t, toSavingsBody(f.wallet, savings))

	if len(st.Terms) != 1 || st.Terms[0].CounterpartAccountID != savings || st.Terms[0].CategoryID != "" ||
		amountOf(st.Terms[0].Amount) != "-500.00" || st.NextOccurrence != "2026-04-01" {
		t.Fatalf("created = %+v", st)
	}

	if got := f.getScheduled(t, st.ScheduledTransactionID); len(got.Terms) != 1 ||
		got.Terms[0].CounterpartAccountID != savings {
		t.Errorf("read = %+v", got)
	}

	occurrences := f.occurrences(t, st.ScheduledTransactionID, "2026-02-01", "2026-04-30")
	if got, want := datesAndStates(occurrences), []string{
		"2026-02-01 OVERDUE -500.00", "2026-03-01 OVERDUE -500.00", "2026-04-01 UPCOMING -500.00",
	}; !slices.Equal(got, want) {
		t.Errorf("occurrences = %v, want %v", got, want)
	}

	for _, o := range occurrences {
		if o.CounterpartAccountID != savings || o.AccountID != f.wallet {
			t.Errorf("occurrence %s = %+v, want it on the wallet, naming savings", o.Date, o)
		}
	}

	for name, account := range map[string]string{"the wallet": f.wallet, "savings": savings} {
		if got := f.listedOn(t, account); !slices.Equal(got, []string{st.ScheduledTransactionID}) {
			t.Errorf("on %s = %v, want the Scheduled Transfer", name, got)
		}
	}

	// The sign is the Account's side, with no direction check: money in
	// from savings is fine too.
	back := toSavingsBody(f.wallet, savings)
	back["amount"] = eur("200.00")
	f.createScheduled(t, back).AssertStatus(t, http.StatusCreated)

	// So is a Transfer from a statement Account to a cash one.
	bank := f.addAccount(t, "Bank", "BANK_ACCOUNT")
	f.createScheduled(t, toSavingsBody(bank, savings)).AssertStatus(t, http.StatusCreated)
}

func TestScheduledTransferValidation(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t, apitest.WithClock(march10))
	f := newFixture(t, app, "alice")
	bob := newFixture(t, app, "bob")
	savings := f.addWallet(t, "Savings", "EUR")
	usd := f.addWallet(t, "Dollars", "USD")
	loan := f.addAccount(t, "Mortgage", "LOAN")
	crypto := f.addAccount(t, "Cold storage", "CRYPTO_WALLET")
	salary := f.category(t, "Salary", "INCOME", "")

	const invalid = "/problems/invalid-scheduled-transaction"

	withCategory := toSavingsBody(f.wallet, savings)
	withCategory["category_id"] = salary

	refused := map[string]struct {
		body   map[string]any
		reason string
	}{
		"an unknown Account":           {toSavingsBody(f.wallet, "019a8b2c-0000-7000-8000-00000000dead"), "UNKNOWN_ACCOUNT"},
		"another Household's Account":  {toSavingsBody(f.wallet, bob.wallet), "UNKNOWN_ACCOUNT"},
		"the same Account":             {toSavingsBody(f.wallet, f.wallet), "SAME_ACCOUNT"},
		"another currency":             {toSavingsBody(f.wallet, usd), "CURRENCY_MISMATCH"},
		"a loan Counterpart Account":   {toSavingsBody(f.wallet, loan), "ACCOUNT_KIND_NOT_SUPPORTED"},
		"a crypto Counterpart Account": {toSavingsBody(f.wallet, crypto), "ACCOUNT_KIND_NOT_SUPPORTED"},
		"from a loan Account":          {toSavingsBody(loan, savings), "ACCOUNT_KIND_NOT_SUPPORTED"},
		"a Category too":               {withCategory, "CATEGORY_AND_TRANSFER"},
	}

	for name, tt := range refused {
		t.Run(name, func(t *testing.T) {
			assertRefused(t, f.createScheduled(t, tt.body), invalid, tt.reason)
		})
	}

	// A Category Scheduled transaction on a loan Account is fine.
	rent := f.category(t, "Rent", "EXPENSE", "")
	f.createScheduled(t, map[string]any{
		"name": "Instalment", "account_id": loan, "category_id": rent, "amount": eur("-700.00"),
		"recurrence": map[string]any{"kind": "MONTHLY"}, "start_date": "2026-02-01",
	}).AssertStatus(t, http.StatusCreated)
}

// A change from a date can turn a Category Scheduled transaction into a
// Scheduled Transfer, keeping the Category before it.
func TestChangingFromACategoryToATransfer(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	salary := f.category(t, "Salary", "INCOME", "")
	savings := f.addWallet(t, "Savings", "EUR")
	usd := f.addWallet(t, "Dollars", "USD")
	st := f.scheduled(t, salaryBody(f.wallet, salary))
	changes := f.path("/scheduled-transactions/" + st.ScheduledTransactionID + "/changes")

	toTransfer := func(counterpart string) map[string]any {
		return map[string]any{
			"from_date": "2026-04-25", "counterpart_account_id": counterpart, "amount": eur("3000.00"),
			"recurrence": map[string]any{"kind": "MONTHLY"},
		}
	}

	assertRefused(t, f.app.Post(t, changes, f.token, toTransfer(usd)), "/problems/invalid-scheduled-transaction",
		"CURRENCY_MISMATCH")

	var changed scheduled
	f.app.Post(t, changes, f.token, toTransfer(savings)).AssertJSON(t, http.StatusOK, &changed)

	if len(changed.Terms) != 2 || changed.Terms[0].CategoryID != salary || changed.Terms[0].CounterpartAccountID != "" ||
		changed.Terms[1].CategoryID != "" || changed.Terms[1].CounterpartAccountID != savings {
		t.Fatalf("changed = %+v, want the Category, then the Transfer", changed)
	}

	if got := f.listedOn(t, savings); !slices.Equal(got, []string{st.ScheduledTransactionID}) {
		t.Errorf("on savings = %v, want the Scheduled Transfer", got)
	}

	occurrences := f.occurrences(t, st.ScheduledTransactionID, "2026-03-01", "2026-05-31")
	if got, want := datesAndStates(occurrences), []string{
		"2026-03-25 UPCOMING 3000.00", "2026-04-25 UPCOMING 3000.00", "2026-05-25 UPCOMING 3000.00",
	}; !slices.Equal(got, want) {
		t.Errorf("occurrences = %v, want %v", got, want)
	}

	// Only the Occurrences of the Transfer term name the Counterpart Account.
	counterparts := make([]string, 0, len(occurrences))
	for _, o := range occurrences {
		counterparts = append(counterparts, o.CounterpartAccountID)
	}

	if want := []string{"", savings, savings}; !slices.Equal(counterparts, want) {
		t.Errorf("counterparts = %v, want %v", counterparts, want)
	}

	// And back to a Category from a later date.
	f.app.Post(t, changes, f.token, map[string]any{
		"from_date": "2026-06-25", "category_id": salary, "amount": eur("3000.00"),
		"recurrence": map[string]any{"kind": "MONTHLY"},
	}).AssertStatus(t, http.StatusOK)

	if again := f.getScheduled(t, st.ScheduledTransactionID); len(again.Terms) != 3 || again.Terms[2].CategoryID != salary {
		t.Errorf("back = %+v, want a third term on the Category", again)
	}
}
