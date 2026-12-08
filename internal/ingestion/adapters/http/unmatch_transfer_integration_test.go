//go:build integration

package http_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

const matchRemovedType = "io.walletaccountant.ledger.match.removed.v1"

// unmatch sends unmatchTransferLegs for the Match.
func (f acceptFixture) unmatch(t *testing.T, matchID string) *apitest.Response {
	t.Helper()

	return f.app.Do(t, http.MethodDelete, apitest.RealmPath+"/households/"+f.household+"/matches/"+matchID, f.token, nil)
}

// unmatched Unmatches the Match, expecting 204.
func (f acceptFixture) unmatched(t *testing.T, matchID string) {
	t.Helper()

	f.unmatch(t, matchID).AssertStatus(t, http.StatusNoContent)
}

// inTransitLeg checks that the Account's one In transit leg is transaction,
// with no Match.
func (f acceptFixture) inTransitLeg(t *testing.T, account, transaction string) {
	t.Helper()

	l := f.legsOf(t, account, "?in_transit=true")
	if len(l) != 1 || l[0].TransactionID != transaction || l[0].MatchID != "" {
		t.Errorf("legs In transit on %s = %+v, want %s alone, unmatched", account, l, transaction)
	}
}

// assertRemovalReasons checks the reason each match.removed recorded, oldest
// first.
func assertRemovalReasons(t *testing.T, app *apitest.App, want ...string) {
	t.Helper()

	var got []string

	for _, d := range app.EventData(t, matchRemovedType) {
		var e struct {
			Reason string `json:"reason"`
		}

		if err := json.Unmarshal([]byte(d), &e); err != nil {
			t.Fatal(err)
		}

		got = append(got, e.Reason)
	}

	if !slices.Equal(got, want) {
		t.Errorf("match.removed reasons = %q, want %q", got, want)
	}
}

// twoByTwo adds a bank Account with Out one and Out two (-1000.00 each, 2
// and 3 January) and a card Account with In one and In two (+1000.00 each,
// the same days), all pending, to f's Household.
func twoByTwo(t *testing.T, f acceptFixture) (bank, card acceptFixture) {
	t.Helper()

	bank = f.addStatementAccount(t, "Bank", "BANK_ACCOUNT", "2026-01-01",
		"Date;Description;Amount\n02/01/2026;Out one;-1.000,00\n03/01/2026;Out two;-1.000,00\n", "0.00")
	card = f.addStatementAccount(t, "Card", "CREDIT_CARD", "2026-01-01",
		"Date;Description;Amount\n02/01/2026;In one;1.000,00\n03/01/2026;In two;1.000,00\n", "2000.00")

	return bank, card
}

// A wrong pairing of two pair-Accepted statement legs is Unmatched: both
// legs are In transit, both rows stay Accepted, no balance moves, the
// Match is gone, and each leg is then Matched to its real other side (spec
// story 7).
func TestUnmatchingAPairAcceptedStatementTransfer(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	bank, card := twoByTwo(t, newAcceptFixture(t, app, "alice"))

	out := bank.accepted(t, "Out one", bank.pair(card, "In two"))
	in := card.legsOf(t, card.account, "")[0]
	bankBalance, cardBalance := bank.balanceOf(t, bank.account), card.balanceOf(t, card.account)

	if in.MatchID == "" {
		t.Fatalf("card leg = %+v, want it Matched", in)
	}

	bank.unmatched(t, in.MatchID)

	bank.inTransitLeg(t, bank.account, out.TransactionID)
	card.inTransitLeg(t, card.account, in.TransactionID)

	for _, s := range []string{bank.stateOf(t, "Out one"), card.stateOf(t, "In two")} {
		if s != "ACCEPTED" {
			t.Errorf("row = %s, want still ACCEPTED", s)
		}
	}

	if b := bank.balanceOf(t, bank.account); b != bankBalance {
		t.Errorf("bank balance = %s, want %s unchanged", b, bankBalance)
	}

	if b := card.balanceOf(t, card.account); b != cardBalance {
		t.Errorf("card balance = %s, want %s unchanged", b, cardBalance)
	}

	if s := bank.matchStatus(t, in.MatchID); s != http.StatusNotFound {
		t.Errorf("getMatch = %d, want 404", s)
	}

	assertRemovalReasons(t, app, "user")

	// Each leg is Matched to its real other side.
	inOne := card.accepted(t, "In one", map[string]any{"transfer_account_id": bank.account})
	outTwo := bank.accepted(t, "Out two", map[string]any{"transfer_account_id": card.account})
	bank.matched(t, out.TransactionID, inOne.TransactionID)
	bank.matched(t, outTwo.TransactionID, in.TransactionID)

	if n := len(bank.legsOf(t, bank.account, "?in_transit=true")) +
		len(card.legsOf(t, card.account, "?in_transit=true")); n != 0 {
		t.Errorf("%d legs In transit, want none", n)
	}
}

// A Match whose leg is booked in a closed month is Unmatched, and the
// month stays closed: removing a Match changes no amount (spec story 7).
func TestUnmatchingALegInAClosedMonth(t *testing.T) {
	t.Parallel()
	f := newAcceptFixture(t, apitest.Start(t), "alice")
	card := f.addStatementAccount(t, "Card", "CREDIT_CARD", "2026-02-01",
		"Date;Description;Amount\n02/02/2026;Payment;1.000,00\n", "1000.00")
	rent := f.accepted(t, "Rent", map[string]any{"transfer_account_id": card.account})
	f.accepted(t, "Salary", map[string]any{"category_id": f.createCategory(t, "Pay", "INCOME")})
	f.closed(t, "2026-01", "2510.50")
	card.accepted(t, "Payment", map[string]any{
		"transfer_account_id": f.account, "match_transaction_id": rent.TransactionID,
	})

	f.unmatched(t, f.legsOf(t, f.account, "")[0].MatchID)

	f.inTransitLeg(t, f.account, rent.TransactionID)

	if m := f.month(t, "2026-01"); m.State != "CLOSED" {
		t.Errorf("January = %s, want CLOSED", m.State)
	}
}

// A manual cash leg Matched to a bank leg is Unmatched: neither exists
// only because of the other, so both stay, In transit.
func TestUnmatchingAManualCashLegFromABankLeg(t *testing.T) {
	t.Parallel()
	f := newTransferFixture(t, apitest.Start(t))
	wallet := f.addCash(t, "Wallet", "EUR", "20.00")
	manual := f.recordLeg(t, wallet, f.account, "2026-01-02", "100.00")
	bank, _ := f.transferred(t, wallet, map[string]any{
		"transfer_account_id": wallet, "match_transaction_id": manual.TransactionID,
	})

	f.unmatched(t, bank.MatchID)

	f.inTransitLeg(t, wallet, manual.TransactionID)
	f.inTransitLeg(t, f.account, bank.TransactionID)

	if b := f.balanceOf(t, wallet); b != "120.00" {
		t.Errorf("wallet balance = %s, want 120.00 unchanged", b)
	}

	if s := f.stateOf(t, "ATM one"); s != "ACCEPTED" {
		t.Errorf("row = %s, want still ACCEPTED", s)
	}
}

// Legs where reversing either reverses the other can't be Unmatched: a cash
// leg an Accept as Transfer recorded, or two legs on cash Accounts. Nothing
// changes (spec story 8).
func TestUnmatchingInseparableLegsIsRefused(t *testing.T) {
	t.Parallel()

	for name, matched := range map[string]func(t *testing.T, f acceptFixture, wallet string) string{
		"an automatic cash leg": func(t *testing.T, f acceptFixture, wallet string) string {
			t.Helper()

			bank, cash := f.transferred(t, wallet, map[string]any{"transfer_account_id": wallet})
			if !cash.CreatedByTransfer {
				t.Fatalf("cash leg = %+v, want the automatic one", cash)
			}

			return bank.MatchID
		},
		"cash ↔ cash": func(t *testing.T, f acceptFixture, wallet string) string {
			t.Helper()

			purse := f.addCash(t, "Purse", "EUR", "0.00")

			return f.recordLeg(t, purse, wallet, "2026-01-02", "-10.00").MatchID
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app := apitest.Start(t)
			f := newTransferFixture(t, app)
			wallet := f.addCash(t, "Wallet", "EUR", "20.00")
			match := matched(t, f, wallet)
			events := app.EventCount(t)

			res := f.unmatch(t, match)
			res.AssertProblem(t, http.StatusConflict, "/problems/match-inseparable")

			if n := app.EventCount(t); n != events {
				t.Errorf("%d events recorded, want none", n-events)
			}

			if s := f.matchStatus(t, match); s != http.StatusOK {
				t.Errorf("getMatch = %d, want 200: the Match stays", s)
			}
		})
	}
}

// An unknown Match, another Household's, one already Unmatched and one
// removed by reversing a leg all get 404, as getMatch does.
func TestUnmatchingAMatchThatIsntThere(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	f := newTransferFixture(t, app)
	wallet := f.addCash(t, "Wallet", "EUR", "20.00")

	unmatchedOnce := f.recordLeg(t, wallet, f.account, "2026-01-02", "100.00")
	bank, _ := f.transferred(t, wallet, map[string]any{
		"transfer_account_id": wallet, "match_transaction_id": unmatchedOnce.TransactionID,
	})
	f.unmatched(t, bank.MatchID)

	f.accepted(t, "ATM two", map[string]any{"transfer_account_id": wallet})

	var reversedLeg legLine

	for _, l := range f.legsOf(t, f.account, "") {
		if l.MatchID != "" {
			reversedLeg = l
		}
	}

	f.reversed(t, reversedLeg.TransactionID)

	bob := newAcceptFixture(t, app, "bob")
	bobsWallet := bob.addCash(t, "Wallet", "EUR", "20.00")
	bobsMatch := bob.recordLeg(t, bobsWallet, bob.addCash(t, "Purse", "EUR", "0.00"), "2026-01-02", "-10.00").MatchID

	for name, res := range map[string]func() *apitest.Response{
		"an unknown Match":    func() *apitest.Response { return f.unmatch(t, "0193b3a0-0000-7000-8000-000000000000") },
		"another Household's": func() *apitest.Response { return f.unmatch(t, bobsMatch) },
		"a Household not the caller's": func() *apitest.Response {
			return bob.app.Do(t, http.MethodDelete, apitest.RealmPath+"/households/"+f.household+"/matches/"+bank.MatchID,
				bob.token, nil)
		},
		"one already Unmatched":    func() *apitest.Response { return f.unmatch(t, bank.MatchID) },
		"one removed by reversing": func() *apitest.Response { return f.unmatch(t, reversedLeg.MatchID) },
	} {
		t.Run(name, func(t *testing.T) {
			res().AssertProblem(t, http.StatusNotFound, "about:blank")
		})
	}

	if s := bob.matchStatus(t, bobsMatch); s != http.StatusOK {
		t.Errorf("bob's Match = %d, want 200: untouched", s)
	}

	assertRemovalReasons(t, app, "user", "reversed")
}

// An Occurrence of a Scheduled Transfer Matched to a leg stays Matched
// after the Transfer's Match is removed: no context consumes match.removed.
func TestUnmatchingLeavesAnOccurrenceMatched(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	bank, card := twoByTwo(t, newAcceptFixture(t, app, "alice"))
	out := bank.accepted(t, "Out one", bank.pair(card, "In one"))
	in := card.legsOf(t, card.account, "")[0]
	base := apitest.RealmPath + "/households/" + bank.household

	var st struct {
		ID string `json:"scheduled_transaction_id"`
	}

	app.Post(t, base+"/scheduled-transactions", bank.token, map[string]any{
		"name": "Card payment", "account_id": bank.account, "counterpart_account_id": card.account,
		"amount":     map[string]any{"amount": json.Number("-1000.00"), "currency": "EUR"},
		"recurrence": map[string]any{"kind": "MONTHLY", "day_of_month": 2}, "start_date": "2026-01-02",
	}).AssertJSON(t, http.StatusCreated, &st)

	occurrence := base + "/scheduled-transactions/" + st.ID + "/occurrences/2026-01-02"
	app.Put(t, occurrence+"/match", bank.token, map[string]string{"transaction_id": out.TransactionID}).
		AssertJSON(t, http.StatusOK, &map[string]any{})

	bank.unmatched(t, in.MatchID)
	app.Drain(t)

	var got struct {
		Items []struct {
			State         string `json:"state"`
			TransactionID string `json:"transaction_id"`
		} `json:"items"`
	}

	app.Get(t, base+"/scheduled-transactions/"+st.ID+"/occurrences?from=2026-01-02&until=2026-01-02", bank.token).
		AssertJSON(t, http.StatusOK, &got)

	if len(got.Items) != 1 || got.Items[0].State != "MATCHED" || got.Items[0].TransactionID != out.TransactionID {
		t.Errorf("occurrence = %+v, want still MATCHED to the Out one leg", got.Items)
	}
}

// An Unmatched statement leg reverses like any In transit leg: its row
// returns to pending, and the other leg stays, In transit and Accepted.
func TestReversingAnUnmatchedStatementLeg(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	bank, card := twoByTwo(t, newAcceptFixture(t, app, "alice"))
	out := bank.accepted(t, "Out one", bank.pair(card, "In one"))
	in := card.legsOf(t, card.account, "")[0]

	bank.unmatched(t, in.MatchID)
	bank.reversed(t, out.TransactionID)

	if s := bank.stateOf(t, "Out one"); s != "PENDING" {
		t.Errorf("Out one = %s, want PENDING", s)
	}

	if s := card.stateOf(t, "In one"); s != "ACCEPTED" {
		t.Errorf("In one = %s, want still ACCEPTED", s)
	}

	card.inTransitLeg(t, card.account, in.TransactionID)

	if b := bank.balanceOf(t, bank.account); b != "2000.00" {
		t.Errorf("bank balance = %s, want 2000.00: the leg's 1000.00 back", b)
	}

	assertRemovalReasons(t, app, "user")
}

// matchedLeg is a Matched Transfer leg: the Account it is on and its
// Transaction.
type matchedLeg struct{ account, transaction string }

// lineOf is the leg's line in its Account's Transaction list.
func (f acceptFixture) lineOf(t *testing.T, l matchedLeg) legLine {
	t.Helper()

	for _, line := range f.legsOf(t, l.account, "") {
		if line.TransactionID == l.transaction {
			return line
		}
	}

	t.Fatalf("no line for %s on %s", l.transaction, l.account)

	return legLine{}
}

// Both legs' lines say whether their Match is inseparable, and that is
// exactly whether Unmatch refuses it: an automatic cash leg and cash ↔
// cash are, a manual cash leg and two statement legs aren't. A line with
// no Match doesn't say.
func TestAListSaysWhetherAMatchIsInseparable(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		inseparable bool
		matched     func(t *testing.T, f acceptFixture, wallet string) (string, [2]matchedLeg)
	}{
		"an automatic cash leg": {true, func(t *testing.T, f acceptFixture, wallet string) (string, [2]matchedLeg) {
			t.Helper()

			bank, cash := f.transferred(t, wallet, map[string]any{"transfer_account_id": wallet})

			return bank.MatchID, [2]matchedLeg{{f.account, bank.TransactionID}, {wallet, cash.TransactionID}}
		}},
		"cash ↔ cash": {true, func(t *testing.T, f acceptFixture, wallet string) (string, [2]matchedLeg) {
			t.Helper()

			purse := f.addCash(t, "Purse", "EUR", "0.00")
			out := f.recordLeg(t, purse, wallet, "2026-01-02", "-10.00")
			in := f.liveLegs(t, wallet)[0]

			return out.MatchID, [2]matchedLeg{{purse, out.TransactionID}, {wallet, in.TransactionID}}
		}},
		"a manual cash leg": {false, func(t *testing.T, f acceptFixture, wallet string) (string, [2]matchedLeg) {
			t.Helper()

			manual := f.recordLeg(t, wallet, f.account, "2026-01-02", "100.00")
			bank, _ := f.transferred(t, wallet, map[string]any{
				"transfer_account_id": wallet, "match_transaction_id": manual.TransactionID,
			})

			return bank.MatchID, [2]matchedLeg{{f.account, bank.TransactionID}, {wallet, manual.TransactionID}}
		}},
		"two statement legs": {false, func(t *testing.T, f acceptFixture, _ string) (string, [2]matchedLeg) {
			t.Helper()

			bank, card := twoByTwo(t, f)
			out := bank.accepted(t, "Out one", map[string]any{"transfer_account_id": card.account})
			in := card.accepted(t, "In one", map[string]any{"transfer_account_id": bank.account})

			return f.matched(t, out.TransactionID, in.TransactionID).MatchID,
				[2]matchedLeg{{bank.account, out.TransactionID}, {card.account, in.TransactionID}}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newTransferFixture(t, apitest.Start(t))
			wallet := f.addCash(t, "Wallet", "EUR", "20.00")
			match, legs := c.matched(t, f, wallet)

			for _, l := range legs {
				line := f.lineOf(t, l)
				if line.MatchID != match || line.MatchInseparable == nil || *line.MatchInseparable != c.inseparable {
					t.Errorf("line %+v, want Match %s with match_inseparable %t", line, match, c.inseparable)
				}
			}

			want := http.StatusNoContent
			if c.inseparable {
				want = http.StatusConflict
			}

			if s := f.unmatch(t, match).Status; s != want {
				t.Fatalf("unmatchTransferLegs = %d, want %d", s, want)
			}

			if c.inseparable {
				return
			}

			for _, l := range legs {
				if line := f.lineOf(t, l); line.MatchID != "" || line.MatchInseparable != nil {
					t.Errorf("line %+v after Unmatch, want no Match and no match_inseparable", line)
				}
			}
		})
	}
}

// Recording a cash ↔ cash Transfer answers its leg already Matched, and
// Inseparable, as the list says; a cash leg to a bank Account answers In
// transit, with neither.
func TestARecordedLegSaysWhetherItsMatchIsInseparable(t *testing.T) {
	t.Parallel()
	f := newTransferFixture(t, apitest.Start(t))
	wallet := f.addCash(t, "Wallet", "EUR", "20.00")
	purse := f.addCash(t, "Purse", "EUR", "0.00")

	moved := f.recordLeg(t, purse, wallet, "2026-01-02", "-10.00")
	if moved.MatchID == "" || moved.MatchInseparable == nil || !*moved.MatchInseparable {
		t.Errorf("cash ↔ cash leg = %+v, want Matched with match_inseparable true", moved)
	}

	if listed := f.lineOf(t, matchedLeg{purse, moved.TransactionID}); listed.MatchInseparable == nil ||
		!*listed.MatchInseparable {
		t.Errorf("listed leg = %+v, want match_inseparable true, as recorded", listed)
	}

	inTransit := f.recordLeg(t, wallet, f.account, "2026-01-03", "100.00")
	if inTransit.MatchID != "" || inTransit.MatchInseparable != nil {
		t.Errorf("leg to the bank = %+v, want In transit with no match_inseparable", inTransit)
	}
}
