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

const invalidMatch = "/problems/invalid-occurrence-match"

type suggested struct {
	TransactionID string `json:"transaction_id"`
	AccountID     string `json:"account_id"`
	Amount        money  `json:"amount"`
}

type matchedOccurrence struct {
	occurrence

	TransactionID string     `json:"transaction_id"`
	Suggestion    *suggested `json:"suggestion"`
}

type scheduledMatch struct {
	ScheduledTransactionID string `json:"scheduled_transaction_id"`
	Name                   string `json:"name"`
	OccurrenceDate         string `json:"occurrence_date"`
}

type badgedTransaction struct {
	TransactionID  string          `json:"transaction_id"`
	ScheduledMatch *scheduledMatch `json:"scheduled_match"`
}

// rentBody is 80.00 out for the Category on the 1st of each month from
// 2026-01-01, on the account.
func rentBody(name, account, category string) map[string]any {
	return map[string]any{
		"name": name, "account_id": account, "category_id": category, "amount": eur("-80.00"),
		"recurrence": map[string]any{"kind": "MONTHLY"}, "start_date": "2026-01-01",
	}
}

// spend records a cash Transaction with the body's fields on the account.
func (f fixture) spend(t *testing.T, account string, body map[string]any) string {
	t.Helper()

	if _, ok := body["description"]; !ok {
		body["description"] = "Spent"
	}

	var tx struct {
		TransactionID string `json:"transaction_id"`
	}

	f.app.Post(t, f.path("/accounts/"+account+"/transactions"), f.token, body).AssertJSON(t, http.StatusCreated, &tx)

	return tx.TransactionID
}

func (f fixture) occurrencePath(st, date, what string) string {
	return f.path("/scheduled-transactions/" + st + "/occurrences/" + date + "/" + what)
}

func (f fixture) match(t *testing.T, st, date, transaction string) *apitest.Response {
	t.Helper()

	return f.app.Put(t, f.occurrencePath(st, date, "match"), f.token, map[string]string{"transaction_id": transaction})
}

func (f fixture) matched(t *testing.T, st, date, transaction string) matchedOccurrence {
	t.Helper()

	var o matchedOccurrence
	f.match(t, st, date, transaction).AssertJSON(t, http.StatusOK, &o)

	return o
}

// listOccurrences returns the Household's Occurrences; query may be empty.
func (f fixture) listOccurrences(t *testing.T, query string) []matchedOccurrence {
	t.Helper()

	var list struct {
		Items []matchedOccurrence `json:"items"`
	}

	f.app.Get(t, f.path("/occurrences"+query), f.token).AssertJSON(t, http.StatusOK, &list)

	return list.Items
}

func (f fixture) scheduleOccurrences(t *testing.T, st, from, until string) []matchedOccurrence {
	t.Helper()

	var list struct {
		Items []matchedOccurrence `json:"items"`
	}

	f.app.Get(t, f.path("/scheduled-transactions/"+st+"/occurrences?from="+from+"&until="+until), f.token).
		AssertJSON(t, http.StatusOK, &list)

	return list.Items
}

// summary lists the Occurrences as "date name state suggestion".
func summary(list []matchedOccurrence) []string {
	out := make([]string, 0, len(list))

	for _, o := range list {
		s := o.Date + " " + o.Name + " " + o.State
		if o.Suggestion != nil {
			s += " " + o.Suggestion.TransactionID
		}

		if o.TransactionID != "" {
			s += " =" + o.TransactionID
		}

		out = append(out, s)
	}

	return out
}

// badge returns the Match badge of the Transaction in the account's list.
func (f fixture) badge(t *testing.T, account, transaction string) *scheduledMatch {
	t.Helper()

	var page struct {
		Items []badgedTransaction `json:"items"`
	}

	f.app.Get(t, f.path("/accounts/"+account+"/transactions"), f.token).AssertJSON(t, http.StatusOK, &page)

	for _, it := range page.Items {
		if it.TransactionID == transaction {
			return it.ScheduledMatch
		}
	}

	t.Fatalf("transaction %s isn't on account %s", transaction, account)

	return nil
}

func assertMatchRefused(t *testing.T, r *apitest.Response, status int, reason string) {
	t.Helper()

	r.AssertProblem(t, status, invalidMatch)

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

// A booked Transaction is suggested for the Occurrence it fits, confirmed,
// shown with the Match badge, and Unmatched again (scheduled-transactions
// stories 13, 15, 17, 18).
func TestSuggestingConfirmingAndUnmatching(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	rent := f.category(t, "Rent", "EXPENSE", "")
	st := f.scheduled(t, rentBody("Rent", f.wallet, rent)).ScheduledTransactionID

	paid := f.spend(t, f.wallet, map[string]any{"date": "2026-03-02", "amount": eur("-80.00"), "category_id": rent})

	if got, want := summary(f.listOccurrences(t, "")), []string{
		"2026-01-01 Rent OVERDUE", "2026-02-01 Rent OVERDUE", "2026-03-01 Rent OVERDUE " + paid, "2026-04-01 Rent UPCOMING",
	}; !slices.Equal(got, want) {
		t.Fatalf("occurrences = %v, want %v", got, want)
	}

	if got := f.scheduleOccurrences(t, st, "2026-03-01", "2026-03-01"); len(got) != 1 || got[0].Suggestion == nil ||
		got[0].Suggestion.TransactionID != paid || got[0].Suggestion.AccountID != f.wallet ||
		amountOf(got[0].Suggestion.Amount) != "-80.00" {
		t.Errorf("schedule's occurrences = %+v, want the suggestion", got)
	}

	if got := f.listOccurrences(t, "?until=2026-03-10"); len(got) != 3 {
		t.Errorf("until today = %v, want no upcoming one", summary(got))
	}

	o := f.matched(t, st, "2026-03-01", paid)
	if o.State != "MATCHED" || o.TransactionID != paid || o.Suggestion != nil {
		t.Errorf("matched = %+v", o)
	}

	// Again with the same Transaction changes nothing.
	f.matched(t, st, "2026-03-01", paid)

	if got := summary(f.listOccurrences(t, "")); slices.ContainsFunc(got, func(s string) bool { return s[:10] == "2026-03-01" }) {
		t.Errorf("occurrences = %v, want the Matched one gone", got)
	}

	if b := f.badge(t, f.wallet, paid); b == nil || *b != (scheduledMatch{
		ScheduledTransactionID: st, Name: "Rent",
		OccurrenceDate: "2026-03-01",
	}) {
		t.Errorf("badge = %+v", b)
	}

	// The badge and the settlements rebuild from the events.
	f.app.Rebuild(t)

	if b := f.badge(t, f.wallet, paid); b == nil || b.OccurrenceDate != "2026-03-01" {
		t.Errorf("rebuilt badge = %+v", b)
	}

	f.app.Do(t, http.MethodDelete, f.occurrencePath(st, "2026-03-01", "match"), f.token, nil).
		AssertStatus(t, http.StatusNoContent)
	f.app.Do(t, http.MethodDelete, f.occurrencePath(st, "2026-03-01", "match"), f.token, nil).
		AssertStatus(t, http.StatusNoContent)

	if b := f.badge(t, f.wallet, paid); b != nil {
		t.Errorf("badge after unmatch = %+v", b)
	}

	if got := summary(f.scheduleOccurrences(t, st, "2026-03-01", "2026-03-01")); !slices.Equal(got,
		[]string{"2026-03-01 Rent OVERDUE " + paid}) {
		t.Errorf("after unmatch = %v", got)
	}

	if n := len(f.app.EventActors(t, "io.walletaccountant.planning.occurrence.matched.v1")); n != 1 {
		t.Errorf("%d occurrence.matched events, want 1", n)
	}

	f.app.Get(t, f.path("/occurrences?until=2026-03-09"), f.token).AssertProblem(t, http.StatusBadRequest, "about:blank")
	f.app.Get(t, f.path("/occurrences?until=2027-03-11"), f.token).AssertProblem(t, http.StatusBadRequest, "about:blank")
}

// Each candidate rule refuses on its own; the same Party under another
// Category, any candidate (not only the suggested one) and a closed month
// are fine (scheduled-transactions spec "Matching").
func TestWhichTransactionsAreCandidates(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	rent := f.category(t, "Rent", "EXPENSE", "")
	food := f.category(t, "Food", "EXPENSE", "")
	other := f.addWallet(t, "Other", "EUR")

	body := rentBody("Rent", f.wallet, rent)
	body["party"] = "Landlord"
	body["tolerance"] = eur("5.00")
	st := f.scheduled(t, body).ScheduledTransactionID

	refused := map[string]map[string]any{
		"over the tolerance": {"date": "2026-02-01", "amount": eur("-85.01"), "category_id": rent},
		"the wrong sign":     {"date": "2026-02-01", "amount": eur("80.00"), "party": "Landlord"},
		"outside the window": {"date": "2026-02-07", "amount": eur("-80.00"), "category_id": rent},
		"neither Category nor Party": {
			"date": "2026-02-01", "amount": eur("-80.00"), "category_id": food, "party": "Grocer",
		},
	}

	for name, b := range refused {
		tx := f.spend(t, f.wallet, b)
		if r := f.match(t, st, "2026-02-01", tx); r.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: status = %d, want 422", name, r.Status)
		} else {
			assertMatchRefused(t, r, http.StatusUnprocessableEntity, "NOT_A_CANDIDATE")
		}
	}

	onOther := f.spend(t, other, map[string]any{"date": "2026-02-01", "amount": eur("-80.00"), "category_id": rent})
	assertMatchRefused(t, f.match(t, st, "2026-02-01", onOther), http.StatusUnprocessableEntity, "NOT_A_CANDIDATE")

	// A reversed Transaction and its reversal are never candidates.
	reversed := f.spend(t, f.wallet, map[string]any{"date": "2026-02-02", "amount": eur("-80.00"), "category_id": rent})

	var reversal struct {
		TransactionID string `json:"transaction_id"`
	}

	f.app.Post(t, f.path("/transactions/"+reversed+"/reverse"), f.token, nil).AssertJSON(t, http.StatusCreated, &reversal)
	assertMatchRefused(t, f.match(t, st, "2026-02-01", reversed), http.StatusUnprocessableEntity, "NOT_A_CANDIDATE")
	assertMatchRefused(t, f.match(t, st, "2026-02-01", reversal.TransactionID), http.StatusUnprocessableEntity,
		"NOT_A_CANDIDATE")

	assertMatchRefused(t, f.match(t, st, "2026-02-02", reversed), http.StatusUnprocessableEntity, "NO_SUCH_OCCURRENCE")
	f.match(t, st, "2026-02-01", "019a8b2c-0000-7000-8000-00000000dead").
		AssertProblem(t, http.StatusUnprocessableEntity, invalidMatch)

	// The same Party, trimmed and ignoring case, under another Category;
	// not the suggested one, which is the closer exact Rent.
	closer := f.spend(t, f.wallet, map[string]any{"date": "2026-01-01", "amount": eur("-80.00"), "category_id": rent})
	party := f.spend(t, f.wallet, map[string]any{
		"date": "2026-01-04", "amount": eur("-82.00"), "category_id": food, "party": " landlord ",
	})

	if got := f.scheduleOccurrences(t, st, "2026-01-01", "2026-01-01"); got[0].Suggestion == nil ||
		got[0].Suggestion.TransactionID != closer {
		t.Fatalf("suggestion = %+v, want the closer one", got[0].Suggestion)
	}

	// January is closed (the count on 2026-02-01 includes that day's
	// Transactions): Matching doesn't book anything, so it doesn't matter.
	f.app.Post(t, f.path("/accounts/"+f.wallet+"/months/2026-01/close"), f.token,
		map[string]any{"statement_balance": eur("-147.01"), "counted_on": "2026-02-01"}).
		AssertJSON(t, http.StatusOK, &map[string]any{})

	if o := f.matched(t, st, "2026-01-01", party); o.State != "MATCHED" || o.TransactionID != party {
		t.Errorf("matched = %+v", o)
	}
}

// A Scheduled Transfer Matches a leg on either Account; reversing the
// unmatched leg of a cash ↔ cash Transfer reverses the Matched one too,
// which Unmatches it once the worker catches up (scheduled-transactions
// story 16).
func TestMatchingAScheduledTransfer(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	savings := f.addWallet(t, "Savings", "EUR")

	st := f.scheduled(t, map[string]any{
		"name": "To savings", "account_id": f.wallet, "counterpart_account_id": savings, "amount": eur("-20.00"),
		"recurrence": map[string]any{"kind": "MONTHLY", "day_of_month": 5}, "start_date": "2026-02-05",
	}).ScheduledTransactionID

	var sent struct {
		TransactionID string `json:"transaction_id"`
	}

	f.app.Post(t, f.path("/accounts/"+f.wallet+"/transactions"), f.token, map[string]any{
		"date": "2026-02-06", "amount": eur("-20.00"), "description": "To savings", "counterpart_account_id": savings,
	}).AssertJSON(t, http.StatusCreated, &sent)

	var legs struct {
		Items []struct {
			TransactionID string `json:"transaction_id"`
		} `json:"items"`
	}

	f.app.Get(t, f.path("/accounts/"+savings+"/transactions?in_transit=false"), f.token).
		AssertJSON(t, http.StatusOK, &legs)

	received := legs.Items[len(legs.Items)-1].TransactionID

	if got := f.scheduleOccurrences(t, st, "2026-02-05", "2026-02-05"); got[0].Suggestion == nil ||
		(got[0].Suggestion.TransactionID != sent.TransactionID && got[0].Suggestion.TransactionID != received) {
		t.Fatalf("suggestion = %+v, want a leg of the Transfer", got[0].Suggestion)
	}

	if o := f.matched(t, st, "2026-02-05", received); o.TransactionID != received {
		t.Fatalf("matched = %+v, want the leg on the Counterpart Account", o)
	}

	if b := f.badge(t, savings, received); b == nil || b.Name != "To savings" {
		t.Errorf("badge = %+v", b)
	}

	f.app.Post(t, f.path("/transactions/"+sent.TransactionID+"/reverse"), f.token, nil).
		AssertJSON(t, http.StatusCreated, &map[string]any{})

	if got := f.scheduleOccurrences(t, st, "2026-02-05", "2026-02-05"); got[0].State != "MATCHED" {
		t.Errorf("before the worker = %s, want still MATCHED", got[0].State)
	}

	f.app.Drain(t)

	if got := f.scheduleOccurrences(t, st, "2026-02-05", "2026-02-05"); got[0].State != "OVERDUE" ||
		got[0].Suggestion != nil {
		t.Errorf("after the worker = %+v, want OVERDUE with nothing to suggest", got[0])
	}

	if n := len(f.app.EventActors(t, "io.walletaccountant.planning.occurrence.unmatched.v1")); n != 1 {
		t.Errorf("%d occurrence.unmatched events, want 1", n)
	}
}

// Two Occurrences competing for one Transaction: the closer one is
// suggested it, greedily by date distance.
func TestTwoOccurrencesCompeteForOneTransaction(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	rent := f.category(t, "Rent", "EXPENSE", "")

	first := f.scheduled(t, rentBody("First", f.wallet, rent)).ScheduledTransactionID
	later := rentBody("Second", f.wallet, rent)
	later["recurrence"] = map[string]any{"kind": "MONTHLY", "day_of_month": 4}
	second := f.scheduled(t, later).ScheduledTransactionID

	paid := f.spend(t, f.wallet, map[string]any{"date": "2026-03-03", "amount": eur("-80.00"), "category_id": rent})

	if got := f.scheduleOccurrences(t, second, "2026-03-04", "2026-03-04"); got[0].Suggestion == nil ||
		got[0].Suggestion.TransactionID != paid {
		t.Errorf("second = %+v, want the Transaction, a day away", got[0].Suggestion)
	}

	if got := f.scheduleOccurrences(t, first, "2026-03-01", "2026-03-01"); got[0].Suggestion != nil {
		t.Errorf("first = %+v, want none: the Transaction is suggested once", got[0].Suggestion)
	}

	// Any candidate can be confirmed, not only the suggested one; then the
	// other can't have it.
	f.matched(t, first, "2026-03-01", paid)
	assertMatchRefused(t, f.match(t, second, "2026-03-04", paid), http.StatusConflict, "TRANSACTION_ALREADY_MATCHED")

	if got := f.scheduleOccurrences(t, second, "2026-03-04", "2026-03-04"); got[0].Suggestion != nil {
		t.Errorf("second = %+v, want none once it is Matched elsewhere", got[0].Suggestion)
	}
}

// Confirm all reports each Match's outcome, so one stale suggestion doesn't
// block the rest (scheduled-transactions story 14).
func TestConfirmingAllMatches(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	rent := f.category(t, "Rent", "EXPENSE", "")
	st := f.scheduled(t, rentBody("Rent", f.wallet, rent)).ScheduledTransactionID

	jan := f.spend(t, f.wallet, map[string]any{"date": "2026-01-01", "amount": eur("-80.00"), "category_id": rent})
	feb := f.spend(t, f.wallet, map[string]any{"date": "2026-02-02", "amount": eur("-80.00"), "category_id": rent})
	mar := f.spend(t, f.wallet, map[string]any{"date": "2026-03-01", "amount": eur("-80.00"), "category_id": rent})

	var items []map[string]string

	for _, o := range f.listOccurrences(t, "") {
		if o.Suggestion != nil {
			items = append(items, map[string]string{
				"scheduled_transaction_id": st, "date": o.Date, "transaction_id": o.Suggestion.TransactionID,
			})
		}
	}

	if len(items) != 3 {
		t.Fatalf("suggestions = %v, want three", items)
	}

	// February goes stale: it is Skipped meanwhile.
	f.app.Put(t, f.occurrencePath(st, "2026-02-01", "skip"), f.token, nil).AssertStatus(t, http.StatusOK)

	items = append(items, map[string]string{
		"scheduled_transaction_id": "019a8b2c-0000-7000-8000-00000000dead", "date": "2026-03-01", "transaction_id": mar,
	})

	var res struct {
		Items []struct {
			Date          string `json:"date"`
			TransactionID string `json:"transaction_id"`
			Outcome       string `json:"outcome"`
		} `json:"items"`
	}

	f.app.Post(t, f.path("/occurrence-matches"), f.token, map[string]any{"items": items}).
		AssertJSON(t, http.StatusOK, &res)

	got := make([]string, 0, len(res.Items))
	for _, it := range res.Items {
		got = append(got, it.Date+" "+it.TransactionID+" "+it.Outcome)
	}

	if want := []string{
		"2026-01-01 " + jan + " MATCHED", "2026-02-01 " + feb + " OCCURRENCE_SETTLED", "2026-03-01 " + mar + " MATCHED",
		"2026-03-01 " + mar + " NOT_FOUND",
	}; !slices.Equal(got, want) {
		t.Errorf("outcomes = %v, want %v", got, want)
	}

	tooMany := make([]map[string]string, 101)
	for i := range tooMany {
		tooMany[i] = items[0]
	}

	f.app.Post(t, f.path("/occurrence-matches"), f.token, map[string]any{"items": tooMany}).
		AssertStatus(t, http.StatusBadRequest)
}

// Confirming the same Match twice at once records it once; Matching one
// Transaction to two Occurrences at once Matches one, and the other is
// refused, by the unique index when they race.
func TestConcurrentConfirms(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	rent := f.category(t, "Rent", "EXPENSE", "")
	first := f.scheduled(t, rentBody("First", f.wallet, rent)).ScheduledTransactionID
	second := f.scheduled(t, rentBody("Second", f.wallet, rent)).ScheduledTransactionID
	paid := f.spend(t, f.wallet, map[string]any{"date": "2026-03-01", "amount": eur("-80.00"), "category_id": rent})

	statuses := func(paths ...string) []int {
		out := make([]int, len(paths))

		var wg sync.WaitGroup

		for i, st := range paths {
			wg.Go(func() { out[i] = f.match(t, st, "2026-03-01", paid).Status })
		}

		wg.Wait()
		slices.Sort(out)

		return out
	}

	if got := statuses(first, first); !slices.Equal(got, []int{http.StatusOK, http.StatusOK}) {
		t.Errorf("double confirm = %v, want both 200", got)
	}

	if n := len(f.app.EventActors(t, "io.walletaccountant.planning.occurrence.matched.v1")); n != 1 {
		t.Errorf("%d occurrence.matched events, want 1", n)
	}

	f.app.Do(t, http.MethodDelete, f.occurrencePath(first, "2026-03-01", "match"), f.token, nil).
		AssertStatus(t, http.StatusNoContent)

	if got := statuses(first, second); !slices.Equal(got, []int{http.StatusOK, http.StatusConflict}) {
		t.Errorf("two Occurrences, one Transaction = %v, want 200 and 409", got)
	}
}

// Skip and Unskip; a Skip that was undone still keeps the Scheduled
// transaction from being deleted, and settled Occurrences hold changes and
// ends after them (scheduled-transactions stories 10, 11, 12).
func TestSkippingUnskippingAndDeleting(t *testing.T) {
	t.Parallel()
	f := newFixture(t, apitest.Start(t, apitest.WithClock(march10)), "alice")
	rent := f.category(t, "Rent", "EXPENSE", "")
	st := f.scheduled(t, rentBody("Rent", f.wallet, rent)).ScheduledTransactionID

	var o matchedOccurrence
	f.app.Put(t, f.occurrencePath(st, "2026-02-01", "skip"), f.token, nil).AssertJSON(t, http.StatusOK, &o)

	if o.State != "SKIPPED" || o.Date != "2026-02-01" {
		t.Errorf("skipped = %+v", o)
	}

	f.app.Put(t, f.occurrencePath(st, "2026-02-01", "skip"), f.token, nil).AssertStatus(t, http.StatusOK)

	if got := summary(f.listOccurrences(t, "?until=2026-03-10")); !slices.Equal(got, []string{
		"2026-01-01 Rent OVERDUE", "2026-03-01 Rent OVERDUE",
	}) {
		t.Errorf("occurrences = %v, want February Skipped", got)
	}

	paid := f.spend(t, f.wallet, map[string]any{"date": "2026-02-01", "amount": eur("-80.00"), "category_id": rent})
	assertMatchRefused(t, f.match(t, st, "2026-02-01", paid), http.StatusConflict, "OCCURRENCE_SETTLED")

	// Settled on 2026-02-01: no change or end on or before it.
	change := map[string]any{
		"from_date": "2026-02-01", "category_id": rent, "amount": eur("-90.00"), "recurrence": map[string]any{"kind": "MONTHLY"},
	}
	assertRefused(t, f.app.Post(t, f.path("/scheduled-transactions/"+st+"/changes"), f.token, change),
		"/problems/invalid-scheduled-transaction", "SETTLED_OCCURRENCE")
	assertRefused(t, f.app.Patch(t, f.path("/scheduled-transactions/"+st), f.token, map[string]any{"end_date": "2026-02-01"}),
		"/problems/invalid-scheduled-transaction", "SETTLED_OCCURRENCE")

	f.app.Do(t, http.MethodDelete, f.occurrencePath(st, "2026-02-01", "skip"), f.token, nil).
		AssertStatus(t, http.StatusNoContent)
	f.app.Do(t, http.MethodDelete, f.occurrencePath(st, "2026-02-01", "skip"), f.token, nil).
		AssertStatus(t, http.StatusNoContent)

	if got := f.scheduleOccurrences(t, st, "2026-02-01", "2026-02-01"); got[0].State != "OVERDUE" ||
		got[0].Suggestion == nil || got[0].Suggestion.TransactionID != paid {
		t.Errorf("unskipped = %+v, want OVERDUE with the payment suggested", got[0])
	}

	assertMatchRefused(t, f.app.Put(t, f.occurrencePath(st, "2026-02-02", "skip"), f.token, nil),
		http.StatusUnprocessableEntity, "NO_SUCH_OCCURRENCE")
	assertMatchRefused(t, f.app.Do(t, http.MethodDelete, f.occurrencePath(st, "2026-02-02", "skip"), f.token, nil),
		http.StatusUnprocessableEntity, "NO_SUCH_OCCURRENCE")

	f.app.Do(t, http.MethodDelete, f.path("/scheduled-transactions/"+st), f.token, nil).
		AssertProblem(t, http.StatusConflict, "/problems/scheduled-transaction-settled")

	never := f.scheduled(t, rentBody("Never", f.wallet, rent)).ScheduledTransactionID
	f.app.Do(t, http.MethodDelete, f.path("/scheduled-transactions/"+never), f.token, nil).
		AssertStatus(t, http.StatusNoContent)

	f.app.Put(t, f.occurrencePath(never, "2026-02-01", "skip"), f.token, nil).AssertStatus(t, http.StatusNotFound)
}

// Another Household's Occurrences can't be Matched, Skipped or listed.
func TestAnotherHouseholdsOccurrences(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t, apitest.WithClock(march10))
	f := newFixture(t, app, "alice")
	g := newFixture(t, app, "bob")
	rent := f.category(t, "Rent", "EXPENSE", "")
	st := f.scheduled(t, rentBody("Rent", f.wallet, rent)).ScheduledTransactionID
	paid := f.spend(t, f.wallet, map[string]any{"date": "2026-03-01", "amount": eur("-80.00"), "category_id": rent})

	g.match(t, st, "2026-03-01", paid).AssertStatus(t, http.StatusNotFound)
	g.app.Put(t, g.occurrencePath(st, "2026-03-01", "skip"), g.token, nil).AssertStatus(t, http.StatusNotFound)

	if got := g.listOccurrences(t, ""); len(got) != 0 {
		t.Errorf("bob's occurrences = %v", summary(got))
	}

	app.Get(t, f.path("/occurrences"), g.token).AssertStatus(t, http.StatusNotFound)
}
