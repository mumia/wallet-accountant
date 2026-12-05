//go:build integration

package http_test

import (
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// Until its ticket lands, Unmatch Transfer legs answers 501 and changes
// nothing (standalone-match ticket 01). Ticket 03 deletes its case.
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

	for name, res := range map[string]func() *apitest.Response{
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
