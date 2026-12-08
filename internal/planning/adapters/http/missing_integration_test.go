//go:build integration

package http_test

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// missingNotification is a Household's Notification as the API returns
// it, with the fields of a "missing payment" one.
type missingNotification struct {
	NotificationID         string `json:"notification_id"`
	Kind                   string `json:"kind"`
	ScheduledTransactionID string `json:"scheduled_transaction_id"`
	AccountID              string `json:"account_id"`
	OccurrenceDate         string `json:"occurrence_date"`
	ExpectedAmount         money  `json:"expected_amount"`
	Name                   string `json:"name"`
	CreatedAt              string `json:"created_at"`
	Read                   bool   `json:"read"`
}

func (f fixture) notifications(t *testing.T) []missingNotification {
	t.Helper()

	var list struct {
		Items []missingNotification `json:"items"`
	}

	f.app.Get(t, f.path("/notifications"), f.token).AssertJSON(t, http.StatusOK, &list)

	return list.Items
}

// movableClock is a clock a test moves forward, starting on the date.
type movableClock struct{ now atomic.Pointer[time.Time] }

func newClock(start time.Time) *movableClock {
	c := &movableClock{}
	c.set(start)

	return c
}

func (c *movableClock) set(d time.Time) { c.now.Store(&d) }
func (c *movableClock) read() time.Time { return *c.now.Load() }

func day(d string) time.Time {
	t, err := time.Parse(time.DateOnly, d)
	if err != nil {
		panic(err)
	}

	return t.Add(9 * time.Hour)
}

// monthlyBody is the amount every month for the Category on the wallet,
// from the start date.
func monthlyBody(name, account, category, amount, start string) map[string]any {
	return map[string]any{
		"name": name, "account_id": account, "category_id": category, "amount": eur(amount),
		"recurrence": map[string]any{"kind": "MONTHLY"}, "start_date": start,
	}
}

// The sweep raises one "missing payment" Notification per Overdue
// Occurrence, none for a suggested one or for history from before its term
// was recorded, and never a second one for the same Occurrence
// (scheduled-transactions spec "Missing-payment Notifications", "Sweep").
func TestTheSweepRaisesAMissingPaymentPerOverdueOccurrence(t *testing.T) {
	t.Parallel()

	clock := newClock(day("2026-03-10"))
	f := newFixture(t, apitest.Start(t, apitest.WithClock(clock.read)), "alice")
	bills := f.category(t, "Bills", "EXPENSE", "")

	// Recorded on 10 March: January, February and March are history.
	f.scheduled(t, monthlyBody("Rent", f.wallet, bills, "-80.00", "2026-01-01"))
	phone := f.scheduled(t, monthlyBody("Phone", f.wallet, bills, "-20.00", "2026-03-12")).ScheduledTransactionID
	f.scheduled(t, monthlyBody("Water", f.wallet, bills, "-30.00", "2026-03-11"))

	if raised := f.app.SweepMissingPayments(t); raised != 0 {
		t.Errorf("raised = %d on 10 March, want none for history or what isn't Overdue yet", raised)
	}

	// On 20 March Phone's and Water's March Occurrences are Overdue, but
	// Water's has a suggested Match.
	clock.set(day("2026-03-20"))
	f.cash(t, f.wallet, "2026-03-11", eur("-30.00"), bills)

	if raised := f.app.SweepMissingPayments(t); raised != 1 {
		t.Errorf("raised = %d on 20 March, want Phone's only", raised)
	}

	got := f.notifications(t)
	if len(got) != 1 {
		t.Fatalf("notifications = %+v, want Phone's", got)
	}

	n := got[0]
	if n.NotificationID == "" || n.Kind != "MISSING_PAYMENT" || n.ScheduledTransactionID != phone ||
		n.AccountID != f.wallet || n.OccurrenceDate != "2026-03-12" ||
		n.ExpectedAmount.Amount.String() != "-20.00" || n.ExpectedAmount.Currency != "EUR" || n.Name != "Phone" ||
		n.CreatedAt == "" || n.Read {
		t.Errorf("notification = %+v, want an unread one about Phone's 2026-03-12 Occurrence", n)
	}

	// Sweeping again raises nothing.
	if raised := f.app.SweepMissingPayments(t); raised != 0 {
		t.Errorf("raised = %d sweeping again, want none", raised)
	}

	// Skipping and Unskipping, or Matching and Unmatching, never raises a
	// second one.
	f.app.Put(t, f.occurrencePath(phone, "2026-03-12", "skip"), f.token, nil).AssertStatus(t, http.StatusOK)
	f.app.Do(t, http.MethodDelete, f.occurrencePath(phone, "2026-03-12", "skip"), f.token, nil).
		AssertStatus(t, http.StatusNoContent)

	paid := f.cash(t, f.wallet, "2026-03-13", eur("-20.00"), bills)
	f.matched(t, phone, "2026-03-12", paid)
	f.app.Do(t, http.MethodDelete, f.occurrencePath(phone, "2026-03-12", "match"), f.token, nil).
		AssertStatus(t, http.StatusNoContent)
	f.app.Put(t, f.occurrencePath(phone, "2026-03-12", "skip"), f.token, nil).AssertStatus(t, http.StatusOK)
	f.app.Do(t, http.MethodDelete, f.occurrencePath(phone, "2026-03-12", "skip"), f.token, nil).
		AssertStatus(t, http.StatusNoContent)

	if raised := f.app.SweepMissingPayments(t); raised != 0 {
		t.Errorf("raised = %d after Unskipping, want none", raised)
	}

	if got := f.notifications(t); len(got) != 1 || got[0] != n {
		t.Errorf("notifications = %+v, want only %+v", got, n)
	}

	// The fold is rebuilt from its events.
	f.app.Rebuild(t)

	if got := f.notifications(t); len(got) != 1 || got[0] != n {
		t.Errorf("after rebuild notifications = %+v, want %+v", got, n)
	}

	// On 20 April each April Occurrence is Overdue: Rent's, recorded before
	// it, too. Phone's March one is suggested the cash paid on 13 March now,
	// but it already raised its Notification.
	clock.set(day("2026-04-20"))

	if raised := f.app.SweepMissingPayments(t); raised != 3 {
		t.Errorf("raised = %d on 20 April, want Rent's, Phone's and Water's April Occurrences", raised)
	}

	var dates []string
	for _, n := range f.notifications(t) {
		dates = append(dates, n.Name+" "+n.OccurrenceDate)
	}

	if len(dates) != 4 {
		t.Errorf("notifications = %v, want 4", dates)
	}
}

// A Scheduled transaction changed from a past date raises nothing for the
// history the change rewrote.
func TestAChangeFromAPastDateRaisesNothingForHistory(t *testing.T) {
	t.Parallel()

	clock := newClock(day("2026-01-05"))
	f := newFixture(t, apitest.Start(t, apitest.WithClock(clock.read)), "alice")
	bills := f.category(t, "Bills", "EXPENSE", "")
	phone := f.scheduled(t, monthlyBody("Phone", f.wallet, bills, "-20.00", "2026-01-12")).ScheduledTransactionID

	clock.set(day("2026-03-20"))
	f.app.Post(t, f.path("/scheduled-transactions/"+phone+"/changes"), f.token, map[string]any{
		"from_date": "2026-02-12", "amount": eur("-25.00"), "category_id": bills,
		"recurrence": map[string]any{"kind": "MONTHLY"},
	}).AssertStatus(t, http.StatusOK)

	if raised := f.app.SweepMissingPayments(t); raised != 1 {
		t.Errorf("raised = %d, want January's only: February's and March's term was recorded on 20 March", raised)
	}

	if got := f.notifications(t); len(got) != 1 || got[0].OccurrenceDate != "2026-01-12" ||
		got[0].ExpectedAmount.Amount.String() != "-20.00" {
		t.Errorf("notifications = %+v, want January's", got)
	}
}

// The sweep visits every Realm, then each of its Households, and each
// Household's sweep sees only its own rows (ADR-0014, ADR-0030).
func TestEachHouseholdOfEveryRealmIsSweptInItsOwnScope(t *testing.T) {
	t.Parallel()

	clock := newClock(day("2026-03-10"))
	app := apitest.Start(t, apitest.WithClock(clock.read))
	alice := newFixture(t, app, "alice")
	bob := newFixtureIn(t, app, app.NewRealm(t), "bob")

	alicePhone := alice.scheduled(t, monthlyBody("Phone", alice.wallet, alice.category(t, "Bills", "EXPENSE", ""),
		"-20.00", "2026-03-12")).ScheduledTransactionID
	bobGym := bob.scheduled(t, monthlyBody("Gym", bob.wallet, bob.category(t, "Sport", "EXPENSE", ""),
		"-35.00", "2026-03-11")).ScheduledTransactionID

	clock.set(day("2026-03-20"))

	if raised := app.SweepMissingPayments(t); raised != 2 {
		t.Errorf("raised = %d, want one per Household, in either Realm", raised)
	}

	if got := alice.notifications(t); len(got) != 1 || got[0].ScheduledTransactionID != alicePhone ||
		got[0].AccountID != alice.wallet {
		t.Errorf("alice's notifications = %+v, want her Phone's only", got)
	}

	if got := bob.notifications(t); len(got) != 1 || got[0].ScheduledTransactionID != bobGym ||
		got[0].AccountID != bob.wallet {
		t.Errorf("bob's notifications = %+v, want his Gym's only", got)
	}
}

// The worker runs the sweep at start and then every interval (ADR-0029).
func TestTheWorkerSweepsEveryInterval(t *testing.T) {
	t.Parallel()

	clock := newClock(day("2026-03-10"))
	f := newFixture(t, apitest.Start(t, apitest.WithClock(clock.read),
		apitest.WithSweepInterval(20*time.Millisecond)), "alice")
	f.scheduled(t, monthlyBody("Phone", f.wallet, f.category(t, "Bills", "EXPENSE", ""), "-20.00", "2026-03-12"))

	clock.set(day("2026-03-20"))

	deadline := time.Now().Add(10 * time.Second)

	for {
		got := f.notifications(t)
		if len(got) == 1 && got[0].Kind == "MISSING_PAYMENT" && got[0].OccurrenceDate == "2026-03-12" {
			return
		}

		if len(got) > 1 {
			t.Fatalf("notifications = %+v, want one", got)
		}

		if time.Now().After(deadline) {
			t.Fatalf("notifications = %+v after 10s, want the worker to have raised Phone's", got)
		}

		time.Sleep(20 * time.Millisecond)
	}
}
