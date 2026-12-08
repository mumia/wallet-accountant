//go:build integration

package http_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// Revoking an Admission removes the User from every Household of theirs in
// the Realm at once, or changes nothing (ADR-0030, "Inside a Realm").

const (
	admissionRevokedType = "io.walletaccountant.households.admission.revoked.v1"
	memberRemovedType    = "io.walletaccountant.households.household.memberremoved.v1"
)

func revokeAdmission(t *testing.T, app *apitest.App, r apitest.Realm, token, user string) *apitest.Response {
	t.Helper()

	return app.Do(t, http.MethodDelete, r.Path+"/admissions/"+user, token, nil)
}

// householdIn creates a Household in the Realm as the token's User.
func householdIn(t *testing.T, app *apitest.App, r apitest.Realm, token, name string) string {
	t.Helper()

	var created household
	app.Post(t, r.Path+"/households", token, map[string]string{"name": name, "base_currency": "EUR"}).
		AssertJSON(t, http.StatusCreated, &created)

	return created.HouseholdID
}

// joinIn makes the joiner a member of a Household of the Realm through an
// Invitation the inviter issues.
func joinIn(t *testing.T, app *apitest.App, r apitest.Realm, inviter, joiner, householdID string) {
	t.Helper()

	var issued issuedInvitation
	app.Do(t, http.MethodPost, r.Path+"/households/"+householdID+"/invitations", inviter, nil).
		AssertJSON(t, http.StatusCreated, &issued)
	join(app, t, joiner, issued.Code).AssertJSON(t, http.StatusCreated, &redemption{})
}

func membersIn(t *testing.T, app *apitest.App, r apitest.Realm, token, householdID string) []string {
	t.Helper()

	var list memberList
	app.Get(t, r.Path+"/households/"+householdID+"/members", token).AssertJSON(t, http.StatusOK, &list)

	ids := make([]string, 0, len(list.Items))
	for _, m := range list.Items {
		ids = append(ids, m.UserID)
	}

	return ids
}

func admittedIDs(t *testing.T, app *apitest.App, r apitest.Realm, token string) []string {
	t.Helper()

	var ids []string
	for _, a := range admissions(t, app, r, token) {
		ids = append(ids, a.UserID)
	}

	return ids
}

func TestAnOperatorRevokesAnAdmission(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	carla := app.RegisterIn(t, costas, "https://issuer.example", "carla")
	anaID, beaID, carlaID := userID(t, app, ana), userID(t, app, bea), userID(t, app, carla)
	home := householdIn(t, app, costas, ana, "Home")
	joinIn(t, app, costas, ana, bea, home)
	cabin := householdIn(t, app, costas, carla, "Cabin")
	joinIn(t, app, costas, carla, bea, cabin)

	revokeAdmission(t, app, costas, ana, beaID).AssertStatus(t, http.StatusNoContent)

	if got := membersIn(t, app, costas, ana, home); len(got) != 1 || got[0] != anaID {
		t.Errorf("Home's members = %v, want only Ana", got)
	}

	if got := membersIn(t, app, costas, carla, cabin); len(got) != 1 || got[0] != carlaID {
		t.Errorf("Cabin's members = %v, want only Carla", got)
	}

	if got := admittedIDs(t, app, costas, ana); len(got) != 2 || got[0] != anaID || got[1] != carlaID {
		t.Errorf("admitted = %v, want Ana and Carla", got)
	}

	if got := app.EventData(t, admissionRevokedType); len(got) != 1 || !strings.Contains(got[0], beaID) {
		t.Errorf("admission.revoked events = %v, want one for Bea", got)
	}

	if got := app.EventActors(t, admissionRevokedType); len(got) != 1 || got[0] != anaID {
		t.Errorf("admission.revoked actors = %v, want Ana", got)
	}

	if got := app.EventActors(t, memberRemovedType); len(got) != 2 || got[0] != anaID || got[1] != anaID {
		t.Errorf("memberremoved actors = %v, want Ana twice", got)
	}

	t.Run("every Operator is told", func(t *testing.T) {
		got := realmNotifications(t, app, costas, ana)
		if len(got) != 1 {
			t.Fatalf("realm notifications = %+v, want one", got)
		}

		n := got[0]
		if n.Kind != "ADMISSION_REVOKED" || n.Member == nil || n.Member.UserID != beaID ||
			n.RevokedBy == nil || n.RevokedBy.UserID != anaID || n.RevokedBy.DisplayName != "Ana" ||
			n.RemovedBy != nil || n.PromotedBy != nil || n.DemotedBy != nil || n.Read {
			t.Errorf("notification = %+v, want Bea's Admission revoked by Ana, unread", n)
		}
	})

	t.Run("each Household is told, as for a removal", func(t *testing.T) {
		app.Drain(t)

		for token, h := range map[string]string{ana: home, carla: cabin} {
			got := notificationsIn(t, app, costas, token, h)

			last := got[0]
			if last.Kind != "MEMBER_REMOVED" || last.Member == nil || last.Member.UserID != beaID ||
				last.RemovedBy == nil || last.RemovedBy.UserID != anaID {
				t.Errorf("%s's newest notification = %+v, want Bea removed by Ana", h, last)
			}
		}
	})

	t.Run("the User no longer sees the Realm or its Households", func(t *testing.T) {
		app.Get(t, costas.Path, bea).AssertStatus(t, http.StatusNotFound)
		app.Get(t, costas.Path+"/households/"+home, bea).AssertStatus(t, http.StatusNotFound)
		app.Get(t, costas.Path+"/households/"+cabin, bea).AssertStatus(t, http.StatusNotFound)
	})

	t.Run("a User with no Admission left is Unregistered", func(t *testing.T) {
		app.Get(t, "/api/me", bea).AssertProblem(t, http.StatusForbidden, "/problems/registration-required")
	})

	t.Run("revoking again finds no Admission", func(t *testing.T) {
		revokeAdmission(t, app, costas, ana, beaID).AssertStatus(t, http.StatusNotFound)
	})

	t.Run("a rebuild keeps the revocation", func(t *testing.T) {
		app.Rebuild(t)

		if got := admittedIDs(t, app, costas, ana); len(got) != 2 {
			t.Errorf("admitted after a rebuild = %v, want Ana and Carla", got)
		}

		app.Get(t, costas.Path, bea).AssertStatus(t, http.StatusNotFound)
	})

	t.Run("a new code admits them again", func(t *testing.T) {
		app.Post(t, "/api/registrations", bea, map[string]string{
			"invitation_code": issueRealmInvitation(t, app, ana, costas).Code, "display_name": "Bea",
		}).AssertJSON(t, http.StatusCreated, &redemption{})

		var got realm
		app.Get(t, costas.Path, bea).AssertJSON(t, http.StatusOK, &got)

		if got.ID != costas.ID.String() || got.IsOperator {
			t.Errorf("realm = %+v, want the Costas, not as an Operator", got)
		}

		assertInNoHousehold(t, app, bea, costas)

		if got := admittedIDs(t, app, costas, ana); len(got) != 3 || got[2] != beaID {
			t.Errorf("admitted = %v, want Bea admitted again, last", got)
		}

		if got := app.EventData(t, "io.walletaccountant.households.admission.granted.v1"); !containsAll(got, beaID, 2) {
			t.Errorf("admission.granted events = %v, want Bea's twice", got)
		}
	})
}

// notificationsIn lists a Household's Notifications in the Realm, newest
// first.
func notificationsIn(t *testing.T, app *apitest.App, r apitest.Realm, token, householdID string) []notification {
	t.Helper()

	var list struct {
		Items []notification `json:"items"`
	}
	app.Get(t, r.Path+"/households/"+householdID+"/notifications", token).AssertJSON(t, http.StatusOK, &list)

	return list.Items
}

func containsAll(data []string, needle string, times int) bool {
	n := 0

	for _, d := range data {
		if strings.Contains(d, needle) {
			n++
		}
	}

	return n == times
}

// A refused revocation changes nothing: every Household is checked before
// any is touched.
func TestRevokingTheLastMemberOfAHouseholdChangesNothing(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	beaID := userID(t, app, bea)
	home := householdIn(t, app, costas, ana, "Home")
	joinIn(t, app, costas, ana, bea, home)
	householdIn(t, app, costas, bea, "Bea's flat")
	app.Drain(t)
	before := app.EventCount(t)

	p := revokeAdmission(t, app, costas, ana, beaID).AssertProblem(t, http.StatusConflict, "/problems/last-member")

	if !strings.Contains(p.Detail, "Bea's flat") {
		t.Errorf("detail = %q, want it to name Bea's flat", p.Detail)
	}

	app.Drain(t)

	if after := app.EventCount(t); after != before {
		t.Errorf("events: %d, want still %d", after, before)
	}

	if got := membersIn(t, app, costas, ana, home); len(got) != 2 {
		t.Errorf("Home's members = %v, want Ana and Bea still", got)
	}

	if got := householdsIn(t, app, costas, bea); len(got) != 2 {
		t.Errorf("Bea's Households = %+v, want both still", got)
	}

	if got := realmNotifications(t, app, costas, ana); len(got) != 0 {
		t.Errorf("realm notifications = %+v, want none", got)
	}
}

func householdsIn(t *testing.T, app *apitest.App, r apitest.Realm, token string) []household {
	t.Helper()

	var list householdList
	app.Get(t, r.Path+"/households", token).AssertJSON(t, http.StatusOK, &list)

	return list.Items
}

// An Operator must be demoted before their Admission is revoked, so no
// Operator is removed by surprise.
func TestAnOperatorsAdmissionIsNotRevoked(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	anaID, beaID := userID(t, app, ana), userID(t, app, bea)
	app.Put(t, costas.Path+"/operators/"+beaID, ana, nil).AssertStatus(t, http.StatusNoContent)
	before := app.EventCount(t)

	revokeAdmission(t, app, costas, ana, beaID).AssertProblem(t, http.StatusConflict, "/problems/operator-admission")
	revokeAdmission(t, app, costas, ana, anaID).AssertProblem(t, http.StatusConflict, "/problems/operator-admission")

	if after := app.EventCount(t); after != before {
		t.Errorf("events: %d, want still %d", after, before)
	}

	// Demoted first, Bea's Admission can be revoked.
	app.Do(t, http.MethodDelete, costas.Path+"/operators/"+beaID, ana, nil).AssertStatus(t, http.StatusNoContent)
	revokeAdmission(t, app, costas, ana, beaID).AssertStatus(t, http.StatusNoContent)
}

func TestRevokingAUserWithNoAdmissionIsNotFound(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	elsewhere := app.Register(t, "https://issuer.example", "dora") // admitted to another Realm only

	for name, user := range map[string]string{
		"a User of another Realm": userID(t, app, elsewhere),
		"no User":                 uuid.NewString(),
	} {
		t.Run(name, func(t *testing.T) {
			revokeAdmission(t, app, costas, ana, user).AssertStatus(t, http.StatusNotFound)
		})
	}
}

func TestANonOperatorCantRevokeAnAdmission(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	carla := app.RegisterIn(t, costas, "https://issuer.example", "carla")
	before := app.EventCount(t)

	revokeAdmission(t, app, costas, bea, userID(t, app, carla)).
		AssertProblem(t, http.StatusForbidden, "/problems/operator-required")

	if after := app.EventCount(t); after != before {
		t.Errorf("events: %d, want still %d", after, before)
	}

	// Ana, an Operator of the Costas, is not one of the other Realm.
	revokeAdmission(t, app, app.DefaultRealm(), ana, userID(t, app, bea)).
		AssertProblem(t, http.StatusForbidden, "/problems/operator-required")
}

// A revocation touches only the Realm in the path: the User keeps their
// Admission and Households elsewhere, and is not Unregistered.
func TestARevocationTouchesOnlyTheRealmInThePath(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.Register(t, "https://issuer.example", "bea")
	join(app, t, bea, issueRealmInvitation(t, app, ana, costas).Code).AssertJSON(t, http.StatusCreated, &redemption{})
	beaID := userID(t, app, bea)
	defaultRealm := app.DefaultRealm()
	ownHome := householdIn(t, app, defaultRealm, bea, "Bea's flat")
	shared := householdIn(t, app, defaultRealm, ana, "Shared")
	joinIn(t, app, defaultRealm, ana, bea, shared)
	home := householdIn(t, app, costas, ana, "Home")
	joinIn(t, app, costas, ana, bea, home)

	revokeAdmission(t, app, costas, ana, beaID).AssertStatus(t, http.StatusNoContent)

	app.Get(t, costas.Path, bea).AssertStatus(t, http.StatusNotFound)
	app.Get(t, "/api/me", bea).AssertStatus(t, http.StatusOK)

	if got := householdsIn(t, app, defaultRealm, bea); len(got) != 2 {
		t.Errorf("Bea's Households in the other Realm = %+v, want both", got)
	}

	if got := membersIn(t, app, defaultRealm, ana, shared); len(got) != 2 {
		t.Errorf("Shared's members = %v, want Ana and Bea still", got)
	}

	if got := membersIn(t, app, defaultRealm, bea, ownHome); len(got) != 1 || got[0] != beaID {
		t.Errorf("Bea's flat's members = %v, want Bea", got)
	}

	var realms realmList
	app.Get(t, "/api/realms", bea).AssertJSON(t, http.StatusOK, &realms)

	if len(realms.Items) != 1 || realms.Items[0].ID != apitest.RealmID {
		t.Errorf("Bea's Realms = %+v, want only the other one", realms.Items)
	}
}
