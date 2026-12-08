//go:build integration

package http_test

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// matchLegs sends matchTransferLegs with the Transaction IDs, in order.
func (f acceptFixture) matchLegs(t *testing.T, ids ...string) *apitest.Response {
	t.Helper()

	return f.app.Post(t, apitest.RealmPath+"/households/"+f.household+"/matches", f.token, map[string]any{"transaction_ids": ids})
}

// matched Matches the two legs and checks the answer: 201 with a Location
// naming the new Match.
func (f acceptFixture) matched(t *testing.T, first, second string) match {
	t.Helper()

	var m match

	res := f.matchLegs(t, first, second)
	res.AssertJSON(t, http.StatusCreated, &m)

	if want := "/realms/" + apitest.RealmID + "/households/" + f.household + "/matches/" + m.MatchID; res.Header.Get("Location") != want {
		t.Errorf("Location = %q, want %s", res.Header.Get("Location"), want)
	}

	return m
}

// assertLegRefused checks a 422 invalid-transfer with the reason, naming
// the leg transaction ("" for none).
func assertLegRefused(t *testing.T, res *apitest.Response, reason, transaction string) {
	t.Helper()

	assertReason(t, res, reason)

	var p struct {
		TransactionID string `json:"transaction_id"`
	}

	if err := json.Unmarshal(res.Body, &p); err != nil {
		t.Fatal(err)
	}

	if p.TransactionID != transaction {
		t.Errorf("problem names leg %q, want %q", p.TransactionID, transaction)
	}
}

// inTransitRentAndPayment Accepts the bank's Rent row (-1000.00 on
// 2026-01-01) and the card's Payment row (+1000.00) alone, each as a
// Transfer to the other's Account: two legs, both In transit.
func inTransitRentAndPayment(t *testing.T, f acceptFixture, card acceptFixture) (rent, payment acceptedTransaction) {
	t.Helper()

	rent = f.accepted(t, "Rent", map[string]any{"transfer_account_id": card.account})
	payment = card.accepted(t, "Payment", map[string]any{"transfer_account_id": f.account})

	if n := len(f.legsOf(t, f.account, "?in_transit=true")) + len(f.legsOf(t, card.account, "?in_transit=true")); n != 2 {
		t.Fatalf("%d legs In transit, want both", n)
	}

	return rent, payment
}

// A bank leg and a card leg, each Accepted alone as a Transfer to the
// other's Account, are Matched directly: both legs share the new Match,
// which the caller confirmed, and neither is In transit any more (spec
// story 1).
func TestMatchingTwoInTransitStatementLegs(t *testing.T) {
	t.Parallel()
	f := newAcceptFixture(t, apitest.Start(t), "alice")
	card := f.addStatementAccount(t, "Card", "CREDIT_CARD", "2026-01-01",
		"Date;Description;Amount\n02/01/2026;Payment;1.000,00\n", "1000.00")
	rent, payment := inTransitRentAndPayment(t, f, card)

	m := f.matched(t, rent.TransactionID, payment.TransactionID)

	bank, theirs := f.legsOf(t, f.account, ""), f.legsOf(t, card.account, "")
	if len(bank) != 1 || len(theirs) != 1 || bank[0].MatchID != m.MatchID || theirs[0].MatchID != m.MatchID {
		t.Fatalf("legs = %+v and %+v, want both Matched by %s", bank, theirs, m.MatchID)
	}

	var me struct {
		UserID string `json:"user_id"`
	}
	f.app.Get(t, "/api/me", f.token).AssertJSON(t, http.StatusOK, &me)

	var got match
	f.app.Get(t, apitest.RealmPath+"/households/"+f.household+"/matches/"+m.MatchID, f.token).AssertJSON(t, http.StatusOK, &got)

	if got.Kind != "ACCOUNT_TRANSFER" || got.ConfirmedBy != me.UserID || len(got.Legs) != 2 {
		t.Errorf("match = %+v, want an Account transfer confirmed by %s", got, me.UserID)
	}

	legs := map[string]string{}
	for _, l := range got.Legs {
		legs[l.TransactionID] = l.AccountID
	}

	if legs[rent.TransactionID] != f.account || legs[payment.TransactionID] != card.account {
		t.Errorf("match legs = %+v, want the Rent leg on the bank and the Payment leg on the card", got.Legs)
	}

	if got.Legs[1].AccountID < got.Legs[0].AccountID {
		t.Errorf("match legs = %+v, want them in Account ID order", got.Legs)
	}

	if n := len(f.legsOf(t, f.account, "?in_transit=true")) + len(f.legsOf(t, card.account, "?in_transit=true")); n != 0 {
		t.Errorf("%d legs In transit, want none", n)
	}

	if s := card.stateOf(t, "Payment"); s != "ACCEPTED" {
		t.Errorf("Payment = %s, want ACCEPTED", s)
	}
}

// Sending a pair already Matched to each other again, in either order,
// answers 200 with that Match and records nothing (spec story 6).
func TestMatchingAPairAgainAnswersTheExistingMatch(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newAcceptFixture(t, app, "alice")
	card := f.addStatementAccount(t, "Card", "CREDIT_CARD", "2026-01-01",
		"Date;Description;Amount\n02/01/2026;Payment;1.000,00\n", "1000.00")
	rent, payment := inTransitRentAndPayment(t, f, card)
	first := f.matched(t, rent.TransactionID, payment.TransactionID)
	events := app.EventCount(t)

	for name, ids := range map[string][2]string{
		"in the same order":  {rent.TransactionID, payment.TransactionID},
		"in the other order": {payment.TransactionID, rent.TransactionID},
	} {
		t.Run(name, func(t *testing.T) {
			var again match

			res := f.matchLegs(t, ids[0], ids[1])
			res.AssertJSON(t, http.StatusOK, &again)

			if again.MatchID != first.MatchID || again.ConfirmedAt != first.ConfirmedAt {
				t.Errorf("match = %+v, want %+v", again, first)
			}

			if l := res.Header.Get("Location"); l != "" {
				t.Errorf("Location = %q, want none", l)
			}
		})
	}

	if n := app.EventCount(t); n != events {
		t.Errorf("%d events recorded, want none", n-events)
	}
}

// A manual cash leg is Matched to a bank leg whose automatic cash leg was
// reversed alone (spec story 3).
func TestMatchingAManualCashLegToABankLeg(t *testing.T) {
	t.Parallel()
	f := newTransferFixture(t, apitest.Start(t))
	wallet := f.addCash(t, "Wallet", "EUR", "20.00")
	bank, cash := f.transferred(t, wallet, map[string]any{"transfer_account_id": wallet})
	f.reversed(t, cash.TransactionID)

	if l := f.legsOf(t, f.account, "?in_transit=true"); len(l) != 1 || l[0].TransactionID != bank.TransactionID {
		t.Fatalf("bank legs In transit = %+v, want the ATM one leg", l)
	}

	manual := f.recordLeg(t, wallet, f.account, "2026-01-02", "100.00")
	m := f.matched(t, manual.TransactionID, bank.TransactionID)

	if l := f.liveLegs(t, wallet); len(l) != 1 || l[0].TransactionID != manual.TransactionID || l[0].MatchID != m.MatchID {
		t.Errorf("wallet legs = %+v, want the manual leg Matched by %s", l, m.MatchID)
	}

	if n := len(f.legsOf(t, f.account, "?in_transit=true")); n != 0 {
		t.Errorf("%d bank legs In transit, want none", n)
	}
}

// A leg booked in a closed month is Matched to one in the next month, and
// the month stays closed: a Match changes no amount, so no month is checked
// (spec story 2).
func TestMatchingALegInAClosedMonth(t *testing.T) {
	t.Parallel()
	f := newAcceptFixture(t, apitest.Start(t), "alice")
	card := f.addStatementAccount(t, "Card", "CREDIT_CARD", "2026-02-01",
		"Date;Description;Amount\n02/02/2026;Payment;1.000,00\n", "1000.00")
	rent := f.accepted(t, "Rent", map[string]any{"transfer_account_id": card.account})
	f.accepted(t, "Salary", map[string]any{"category_id": f.createCategory(t, "Pay", "INCOME")})
	f.closed(t, "2026-01", "2510.50")
	payment := card.accepted(t, "Payment", map[string]any{"transfer_account_id": f.account})

	f.matched(t, rent.TransactionID, payment.TransactionID)

	if m := f.month(t, "2026-01"); m.State != "CLOSED" {
		t.Errorf("January = %s, want CLOSED", m.State)
	}
}

// The bank's leg of 1 January and the card's of 10 February, 40 days
// apart, are Matched: there is no date window (spec story 4).
func TestMatchingLegsFarApart(t *testing.T) {
	t.Parallel()
	f := newAcceptFixture(t, apitest.Start(t), "alice")
	card := f.addStatementAccount(t, "Card", "CREDIT_CARD", "2026-02-01",
		"Date;Description;Amount\n10/02/2026;Payment;1.000,00\n", "1000.00")
	rent, payment := inTransitRentAndPayment(t, f, card)

	f.matched(t, payment.TransactionID, rent.TransactionID)
}

// Every refusal says why and, when it is about one leg, which one, and
// records nothing (spec story 5).
func TestMatchingTransferLegsIsRefused(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newAcceptFixture(t, app, "alice")
	card := f.addStatementAccount(t, "Card", "CREDIT_CARD", "2026-01-01",
		"Date;Description;Amount\n02/01/2026;Payment;1.000,00\n03/01/2026;Other amount;999,00\n", "1999.00")
	rent, payment := inTransitRentAndPayment(t, f, card)
	otherAmount := card.accepted(t, "Other amount", map[string]any{"transfer_account_id": f.account})
	salary := f.accepted(t, "Salary", map[string]any{"category_id": f.createCategory(t, "Pay", "INCOME")})
	opening := f.openingBalanceTransaction(t)

	wallet := f.addCash(t, "Wallet", "EUR", "20.00")
	purse := f.addCash(t, "Purse", "EUR", "20.00")
	toBank := f.recordLeg(t, wallet, f.account, "2026-01-03", "1000.00")
	fromBank := f.recordLeg(t, wallet, f.account, "2026-01-04", "-1000.00")
	matchedLeg := f.recordLeg(t, wallet, purse, "2026-01-05", "-5.00")

	gone := f.recordLeg(t, wallet, f.account, "2026-01-06", "-7.00")
	reversal := f.reversed(t, gone.TransactionID)

	bob := newAcceptFixture(t, app, "bob")
	bobsWallet := bob.addCash(t, "Wallet", "EUR", "20.00")
	bobsLeg := bob.accepted(t, "Rent", map[string]any{"transfer_account_id": bobsWallet})

	unknown := uuid.NewString()
	events := app.EventCount(t)

	for name, tc := range map[string]struct {
		ids    []string
		reason string
		leg    string
	}{
		"the same ID twice":               {[]string{rent.TransactionID, rent.TransactionID}, "NOT_A_MATCHING_LEG", ""},
		"an unknown ID":                   {[]string{rent.TransactionID, unknown}, "NOT_A_TRANSFER_LEG", unknown},
		"another Household's leg":         {[]string{bobsLeg.TransactionID, rent.TransactionID}, "NOT_A_TRANSFER_LEG", bobsLeg.TransactionID},
		"a Transaction with a Category":   {[]string{rent.TransactionID, salary.TransactionID}, "NOT_A_TRANSFER_LEG", salary.TransactionID},
		"the Opening balance Transaction": {[]string{opening, rent.TransactionID}, "NOT_A_TRANSFER_LEG", opening},
		"a reversal":                      {[]string{reversal.TransactionID, toBank.TransactionID}, "NOT_A_TRANSFER_LEG", reversal.TransactionID},
		"a leg Matched to another leg":    {[]string{rent.TransactionID, matchedLeg.TransactionID}, "LEG_NOT_IN_TRANSIT", matchedLeg.TransactionID},
		"a reversed leg":                  {[]string{gone.TransactionID, toBank.TransactionID}, "LEG_NOT_IN_TRANSIT", gone.TransactionID},
		"neither a leg, the first named":  {[]string{salary.TransactionID, unknown}, "NOT_A_TRANSFER_LEG", salary.TransactionID},
		"two legs not In transit, the first named": {
			[]string{matchedLeg.TransactionID, gone.TransactionID}, "LEG_NOT_IN_TRANSIT", matchedLeg.TransactionID,
		},
		"a leg not In transit, then not a leg": {
			[]string{matchedLeg.TransactionID, unknown}, "NOT_A_TRANSFER_LEG", unknown,
		},
		"amounts not opposite":                 {[]string{rent.TransactionID, otherAmount.TransactionID}, "NOT_A_MATCHING_LEG", ""},
		"legs between different Account pairs": {[]string{rent.TransactionID, toBank.TransactionID}, "NOT_A_MATCHING_LEG", ""},
		"two legs on the same Account":         {[]string{toBank.TransactionID, fromBank.TransactionID}, "NOT_A_MATCHING_LEG", ""},
	} {
		t.Run(name, func(t *testing.T) {
			assertLegRefused(t, f.matchLegs(t, tc.ids...), tc.reason, tc.leg)
		})
	}

	for name, ids := range map[string][]string{
		"one ID":    {rent.TransactionID},
		"three IDs": {rent.TransactionID, payment.TransactionID, toBank.TransactionID},
	} {
		t.Run(name, func(t *testing.T) {
			f.matchLegs(t, ids...).AssertStatus(t, http.StatusBadRequest)
		})
	}

	t.Run("a Household the caller isn't a member of", func(t *testing.T) {
		f.app.Post(t, apitest.RealmPath+"/households/"+bob.household+"/matches", f.token, map[string]any{
			"transaction_ids": []string{rent.TransactionID, payment.TransactionID},
		}).AssertStatus(t, http.StatusNotFound)
	})

	if n := app.EventCount(t); n != events {
		t.Errorf("%d events recorded, want none", n-events)
	}

	if n := len(f.legsOf(t, f.account, "?in_transit=true")) + len(f.legsOf(t, card.account, "?in_transit=true")); n != 3 {
		t.Errorf("%d statement legs In transit, want Rent, Payment and Other amount still", n)
	}
}

// Two Matches sharing one leg, sent at once: exactly one is recorded, and
// the other finds the leg no longer In transit.
func TestTwoMatchesRacingForOneLeg(t *testing.T) {
	t.Parallel()
	f := newAcceptFixture(t, apitest.Start(t), "alice")
	card := f.addStatementAccount(t, "Card", "CREDIT_CARD", "2026-01-01",
		"Date;Description;Amount\n02/01/2026;Payment;1.000,00\n03/01/2026;Payment again;1.000,00\n", "2000.00")
	rent, payment := inTransitRentAndPayment(t, f, card)
	again := card.accepted(t, "Payment again", map[string]any{"transfer_account_id": f.account})

	var (
		wg        sync.WaitGroup
		responses [2]*apitest.Response
	)

	for i, other := range []string{payment.TransactionID, again.TransactionID} {
		wg.Go(func() { responses[i] = f.matchLegs(t, rent.TransactionID, other) })
	}

	wg.Wait()

	statuses := map[int]int{}
	for _, res := range responses {
		statuses[res.Status]++

		if res.Status == http.StatusUnprocessableEntity {
			assertLegRefused(t, res, "LEG_NOT_IN_TRANSIT", rent.TransactionID)
		}
	}

	if statuses[http.StatusCreated] != 1 || statuses[http.StatusUnprocessableEntity] != 1 {
		t.Errorf("statuses = %v, want one 201 and one 422", statuses)
	}

	if l := card.legsOf(t, card.account, "?in_transit=true"); len(l) != 1 {
		t.Errorf("card legs In transit = %+v, want the one that lost", l)
	}
}

// Each leg of a Match carries its own Transaction's booking date, so a
// link to the other leg can open its month: the bank's Rent leg on 1
// January, the card's Payment leg on 2 January. matchTransferLegs and
// getMatch answer the same.
func TestAMatchsLegsCarryTheirBookingDates(t *testing.T) {
	t.Parallel()
	f := newAcceptFixture(t, apitest.Start(t), "alice")
	card := f.addStatementAccount(t, "Card", "CREDIT_CARD", "2026-01-01",
		"Date;Description;Amount\n02/01/2026;Payment;1.000,00\n", "1000.00")
	rent, payment := inTransitRentAndPayment(t, f, card)

	created := f.matched(t, rent.TransactionID, payment.TransactionID)

	var read match
	f.app.Get(t, apitest.RealmPath+"/households/"+f.household+"/matches/"+created.MatchID, f.token).
		AssertJSON(t, http.StatusOK, &read)

	want := map[string]string{rent.TransactionID: "2026-01-01", payment.TransactionID: "2026-01-02"}

	for name, m := range map[string]match{"matchTransferLegs": created, "getMatch": read} {
		got := map[string]string{}
		for _, l := range m.Legs {
			got[l.TransactionID] = l.BookingDate
		}

		if len(got) != 2 || got[rent.TransactionID] != want[rent.TransactionID] ||
			got[payment.TransactionID] != want[payment.TransactionID] {
			t.Errorf("%s legs = %+v, want booking dates %v", name, m.Legs, want)
		}
	}
}
