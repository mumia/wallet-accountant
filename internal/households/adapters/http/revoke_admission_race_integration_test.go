//go:build integration

package http_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/apitest"
	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
)

// A revocation racing another change of the same User's Admission is
// serialized with it, so their outcome is one either order could give
// (consistency map: Revoke Admission). Each test pauses the first request
// just before it commits (apitest.PauseStream), sends the second, waits
// until it either finishes or waits for the first, then lets the first
// commit.

// send runs the request in the background; the channel receives its
// response.
func send(do func() *apitest.Response) <-chan *apitest.Response {
	res := make(chan *apitest.Response, 1)

	go func() { res <- do() }()

	return res
}

func finished(res <-chan *apitest.Response) func() bool {
	return func() bool { return len(res) > 0 }
}

// A promotion and a revocation of the same User can't both succeed, which
// would leave an Operator with no Admission.
func TestARevocationWaitsForAPromotionOfTheSameUser(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	beaID := userID(t, app, bea)

	resume := app.PauseStream(t, costas.ID)
	promoted := send(func() *apitest.Response { return app.Put(t, costas.Path+"/operators/"+beaID, ana, nil) })
	app.AwaitLocked(t, 1, finished(promoted))

	revoked := send(func() *apitest.Response { return revokeAdmission(t, app, costas, ana, beaID) })
	app.AwaitLocked(t, 2, finished(revoked))
	resume()

	(<-promoted).AssertStatus(t, http.StatusNoContent)
	(<-revoked).AssertProblem(t, http.StatusConflict, "/problems/operator-admission")

	for _, a := range admissions(t, app, costas, ana) {
		if a.UserID == beaID {
			return
		}
	}

	t.Errorf("Bea, an Operator, is not admitted")
}

// Joining a Household while being revoked leaves the User a member of none
// of the Realm's: the revocation removes them from the one joined too.
func TestARevocationRemovesTheUserFromAHouseholdTheyJoinMeanwhile(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	anaID, beaID := userID(t, app, ana), userID(t, app, bea)
	cabin := householdIn(t, app, costas, ana, "Cabin")

	var issued issuedInvitation
	app.Do(t, http.MethodPost, costas.Path+"/households/"+cabin+"/invitations", ana, nil).
		AssertJSON(t, http.StatusCreated, &issued)

	resume := app.PauseStream(t, uuid.MustParse(cabin))
	joined := send(func() *apitest.Response { return join(app, t, bea, issued.Code) })
	app.AwaitLocked(t, 1, finished(joined))

	revoked := send(func() *apitest.Response { return revokeAdmission(t, app, costas, ana, beaID) })
	app.AwaitLocked(t, 2, finished(revoked))
	resume()

	(<-joined).AssertJSON(t, http.StatusCreated, &redemption{})
	(<-revoked).AssertStatus(t, http.StatusNoContent)

	if got := membersIn(t, app, costas, ana, cabin); len(got) != 1 || got[0] != anaID {
		t.Errorf("Cabin's members = %v, want only Ana: Bea's Admission is revoked", got)
	}
}

// Another member leaving while a revocation runs makes the User the last
// member of that Household after all: the revocation is refused like any
// other of a last member, and changes nothing.
func TestARevocationRefusesALastMemberLeftBySomeoneLeavingMeanwhile(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	carla := app.RegisterIn(t, costas, "https://issuer.example", "carla")
	beaID, carlaID := userID(t, app, bea), userID(t, app, carla)
	cabin := householdIn(t, app, costas, carla, "Cabin")
	joinIn(t, app, costas, carla, bea, cabin)

	resume := app.PauseStream(t, householdsapp.AdmissionID(costas.ID, uuid.MustParse(beaID)))
	revoked := send(func() *apitest.Response { return revokeAdmission(t, app, costas, ana, beaID) })
	app.AwaitLocked(t, 1, finished(revoked))

	app.Do(t, http.MethodDelete, costas.Path+"/households/"+cabin+"/members/"+carlaID, carla, nil).
		AssertStatus(t, http.StatusNoContent)
	resume()

	(<-revoked).AssertProblem(t, http.StatusConflict, "/problems/last-member")

	if got := membersIn(t, app, costas, bea, cabin); len(got) != 1 || got[0] != beaID {
		t.Errorf("Cabin's members = %v, want Bea still", got)
	}

	if got := admittedIDs(t, app, costas, ana); len(got) != 3 {
		t.Errorf("admitted = %v, want Ana, Bea and Carla still", got)
	}
}
