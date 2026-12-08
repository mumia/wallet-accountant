//go:build integration

package http_test

import (
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
)

// recoveryCode issues the Realm's recovery code with the bootstrap run mode.
func recoveryCode(t *testing.T, app *apitest.App, realm apitest.Realm) string {
	t.Helper()

	printed, err := app.RunBootstrap(t, "--realm", realm.ID.String())
	if err != nil || !printed.Recovery {
		t.Fatalf("bootstrap --realm %s: %+v, %v; want a recovery code", realm.ID, printed, err)
	}

	return printed.Code
}

// A User already admitted to the Realm redeems its recovery code: they
// become an Operator, keep their one Admission, and every Operator hears of
// it with nobody named as the promoter. Nobody is demoted (ADR-0030).
func TestRedeemingARecoveryCodePromotesAnAdmittedUser(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	anaID, beaID := userID(t, app, ana), userID(t, app, bea)
	admittedBefore := len(app.EventData(t, householdsapp.AdmissionGrantedType))

	var redeemed redemption
	join(app, t, bea, recoveryCode(t, app, costas)).AssertJSON(t, http.StatusCreated, &redeemed)

	if redeemed.Realm.ID != costas.ID.String() || !redeemed.Realm.IsOperator || redeemed.Household != nil {
		t.Errorf("redemption = %+v, want the Costas Realm, as an Operator, and no Household", redeemed)
	}

	if got := len(app.EventData(t, householdsapp.AdmissionGrantedType)); got != admittedBefore {
		t.Errorf("admissions granted = %d, want still %d: Bea was already admitted", got, admittedBefore)
	}

	got := admissions(t, app, costas, ana)
	if len(got) != 2 || !got[0].IsOperator || got[0].UserID != anaID || !got[1].IsOperator || got[1].UserID != beaID {
		t.Errorf("admissions = %+v, want Ana still an Operator and Bea one too", got)
	}

	for name, token := range map[string]string{"ana": ana, "bea": bea} {
		notes := realmNotifications(t, app, costas, token)

		if len(notes) != 1 || notes[0].Kind != "OPERATOR_PROMOTED" || notes[0].Member == nil ||
			notes[0].Member.UserID != beaID || notes[0].PromotedBy != nil {
			t.Errorf("%s's notifications = %+v, want Bea promoted by nobody", name, notes)
		}
	}
}

// A User of another Realm redeems the recovery code: they are admitted and
// promoted in one step.
func TestRedeemingARecoveryCodeAdmitsAndPromotesAUserOfAnotherRealm(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.Register(t, "https://issuer.example", "bea")
	beaID := userID(t, app, bea)

	var redeemed redemption
	join(app, t, bea, recoveryCode(t, app, costas)).AssertJSON(t, http.StatusCreated, &redeemed)

	if redeemed.Realm.Name != "The Costas" || !redeemed.Realm.IsOperator {
		t.Errorf("redemption = %+v, want the Costas Realm, as an Operator", redeemed)
	}

	got := admissions(t, app, costas, bea)
	if len(got) != 2 || got[1].UserID != beaID || !got[1].IsOperator {
		t.Errorf("admissions = %+v, want Bea admitted as an Operator", got)
	}
}

// An Operator redeeming the recovery code would gain nothing: 409, and the
// code stays for someone it promotes.
func TestAnOperatorRedeemingARecoveryCodeIsAConflict(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	code := recoveryCode(t, app, costas)
	events := app.EventCount(t)

	join(app, t, ana, code).AssertProblem(t, http.StatusConflict, "/problems/already-operator")

	if got := app.EventCount(t); got != events {
		t.Errorf("the refused redemption recorded %d events, want none", got-events)
	}

	join(app, t, bea, code).AssertStatus(t, http.StatusCreated)
	join(app, t, app.Register(t, "https://issuer.example", "carla"), code).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-invitation")
}

// A recovery and the Notification it raised survive a rebuild.
func TestRebuildingKeepsARecovery(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	code := recoveryCode(t, app, costas)
	join(app, t, bea, code).AssertStatus(t, http.StatusCreated)

	app.Rebuild(t)

	if notes := realmNotifications(t, app, costas, bea); len(notes) != 1 || notes[0].PromotedBy != nil {
		t.Errorf("after a rebuild, Bea's notifications = %+v, want her promotion by nobody", notes)
	}

	join(app, t, app.Register(t, "https://issuer.example", "carla"), code).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-invitation")
}
