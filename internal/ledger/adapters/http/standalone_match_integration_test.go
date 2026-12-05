//go:build integration

package http_test

import (
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// Until their tickets land, Match and Unmatch Transfer legs answer 501 and
// change nothing (standalone-match ticket 01). Each ticket deletes its own
// case.
func TestStandaloneMatchOperationsAnswerNotImplementedYet(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t, apitest.WithClock(march10))
	token := app.Register(t, "https://issuer.example", "alice")
	household := newHousehold(t, app, token)
	wallet := addWallet(t, app, token, household, "40.00")
	purse := addWallet(t, app, token, household, "10.00")
	base := "/api/households/" + household

	var sent cashLeg
	recordCash(t, app, token, household, wallet.AccountID, map[string]any{
		"date": "2026-02-05", "amount": eur("-15.00"), "description": "To the purse",
		"counterpart_account_id": purse.AccountID,
	}).AssertJSON(t, http.StatusCreated, &sent)

	received := legsOn(t, app, token, household, purse.AccountID)
	if len(received) != 1 {
		t.Fatalf("purse legs = %+v, want the one received", received)
	}

	for name, res := range map[string]func() *apitest.Response{
		"matchTransferLegs (02)": func() *apitest.Response {
			return app.Post(t, base+"/matches", token, map[string]any{
				"transaction_ids": []string{sent.TransactionID, received[0].TransactionID},
			})
		},
		"unmatchTransferLegs (03)": func() *apitest.Response {
			return app.Do(t, http.MethodDelete, base+"/matches/"+sent.MatchID, token, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			res().AssertProblem(t, http.StatusNotImplemented, "/problems/not-implemented")
		})
	}

	app.Get(t, base+"/matches/"+sent.MatchID, token).AssertStatus(t, http.StatusOK)
}
