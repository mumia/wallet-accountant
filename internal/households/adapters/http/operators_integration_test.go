//go:build integration

package http_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

type admission struct {
	UserID      string    `json:"user_id"`
	DisplayName string    `json:"display_name"`
	AdmittedAt  time.Time `json:"admitted_at"`
	IsOperator  bool      `json:"is_operator"`
}

type admissionList struct {
	Items []admission `json:"items"`
}

// userID returns the User ID of the token's identity.
func userID(t *testing.T, app *apitest.App, token string) string {
	t.Helper()

	var me struct {
		UserID string `json:"user_id"`
	}

	app.Get(t, "/api/me", token).AssertJSON(t, http.StatusOK, &me)

	return me.UserID
}

func admissions(t *testing.T, app *apitest.App, realm apitest.Realm, token string) []admission {
	t.Helper()

	var got admissionList
	app.Get(t, realm.Path+"/admissions", token).AssertJSON(t, http.StatusOK, &got)

	return got.Items
}

func TestAnOperatorListsWhoIsAdmittedOldestFirst(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")

	got := admissions(t, app, costas, ana)

	if len(got) != 2 {
		t.Fatalf("admissions = %+v, want Ana and Bea", got)
	}

	if got[0].UserID != userID(t, app, ana) || !got[0].IsOperator || got[0].DisplayName != "Ana" ||
		got[0].AdmittedAt.IsZero() {
		t.Errorf("first = %+v, want Ana, the Operator, with her name and when she was admitted", got[0])
	}

	if got[1].UserID != userID(t, app, bea) || got[1].IsOperator || got[1].AdmittedAt.Before(got[0].AdmittedAt) {
		t.Errorf("second = %+v, want Bea, admitted after Ana and not an Operator", got[1])
	}
}

const (
	promotedType = "io.walletaccountant.households.realm.operatorpromoted.v1"
	demotedType  = "io.walletaccountant.households.realm.operatordemoted.v1"
)

func TestAnOperatorPromotesAnAdmittedUser(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	beaID := userID(t, app, bea)
	promotedBefore := len(app.EventData(t, promotedType))

	app.Put(t, costas.Path+"/operators/"+beaID, ana, nil).AssertStatus(t, http.StatusNoContent)

	if got := admissions(t, app, costas, ana); len(got) != 2 || !got[1].IsOperator {
		t.Errorf("admissions = %+v, want Bea an Operator", got)
	}

	data := app.EventData(t, promotedType)
	if len(data) != promotedBefore+1 || data[len(data)-1] != `{"userid": "`+beaID+`"}` {
		t.Errorf("realm.operatorpromoted data = %v, want one more, for Bea", data)
	}

	if actors := app.EventActors(t, promotedType); actors[len(actors)-1] != userID(t, app, ana) {
		t.Errorf("realm.operatorpromoted actors = %v, want Ana last", actors)
	}

	// Bea, now an Operator, may list who is admitted.
	admissions(t, app, costas, bea)
}

func TestPromotingAnOperatorAgainChangesNothing(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	events := app.EventCount(t)

	app.Put(t, costas.Path+"/operators/"+userID(t, app, ana), ana, nil).AssertStatus(t, http.StatusNoContent)

	if got := app.EventCount(t); got != events {
		t.Errorf("events = %d, want still %d", got, events)
	}
}

// Promoting needs an Admission: a User of another Realm, or no User at
// all, isn't found.
func TestPromotingSomeoneNotAdmittedIsNotFound(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	silvas := foundRealm(t, app, app.Register(t, "https://issuer.example", "bea"), "The Silvas")
	carla := userID(t, app, app.RegisterIn(t, silvas, "https://issuer.example", "carla"))
	events := app.EventCount(t)

	for name, user := range map[string]string{"another realm's user": carla, "unknown user": uuid.NewString()} {
		t.Run(name, func(t *testing.T) {
			app.Put(t, costas.Path+"/operators/"+user, ana, nil).AssertProblem(t, http.StatusNotFound, "about:blank")
		})
	}

	if got := app.EventCount(t); got != events {
		t.Errorf("events = %d, want still %d", got, events)
	}
}

func TestAnOperatorDemotesAnotherOperator(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	anaID, beaID := userID(t, app, ana), userID(t, app, bea)
	app.Put(t, costas.Path+"/operators/"+beaID, ana, nil).AssertStatus(t, http.StatusNoContent)

	app.Do(t, http.MethodDelete, costas.Path+"/operators/"+anaID, bea, nil).AssertStatus(t, http.StatusNoContent)

	if got := admissions(t, app, costas, bea); len(got) != 2 || got[0].IsOperator || !got[1].IsOperator {
		t.Errorf("admissions = %+v, want Ana still admitted but no longer an Operator", got)
	}

	if data := app.EventData(t, demotedType); len(data) != 1 || data[0] != `{"userid": "`+anaID+`"}` {
		t.Errorf("realm.operatordemoted data = %v, want Ana's demotion", data)
	}

	if actors := app.EventActors(t, demotedType); len(actors) != 1 || actors[0] != beaID {
		t.Errorf("realm.operatordemoted actors = %v, want Bea", actors)
	}

	app.Get(t, costas.Path+"/admissions", ana).AssertProblem(t, http.StatusForbidden, "/problems/operator-required")
}

func TestAnOperatorDemotesThemselves(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	anaID := userID(t, app, ana)
	app.Put(t, costas.Path+"/operators/"+userID(t, app, bea), ana, nil).AssertStatus(t, http.StatusNoContent)

	app.Do(t, http.MethodDelete, costas.Path+"/operators/"+anaID, ana, nil).AssertStatus(t, http.StatusNoContent)

	if got := admissions(t, app, costas, bea); got[0].IsOperator {
		t.Errorf("admissions = %+v, want Ana no longer an Operator", got)
	}
}

func TestTheLastOperatorCantBeDemoted(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	events := app.EventCount(t)

	app.Do(t, http.MethodDelete, costas.Path+"/operators/"+userID(t, app, ana), ana, nil).
		AssertProblem(t, http.StatusConflict, "/problems/last-operator")

	if got := app.EventCount(t); got != events {
		t.Errorf("events = %d, want still %d", got, events)
	}

	admissions(t, app, costas, ana)
}

func TestDemotingSomeoneWhoIsNotAnOperatorIsNotFound(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")

	for name, user := range map[string]string{"an admitted user": userID(t, app, bea), "unknown user": uuid.NewString()} {
		t.Run(name, func(t *testing.T) {
			app.Do(t, http.MethodDelete, costas.Path+"/operators/"+user, ana, nil).
				AssertProblem(t, http.StatusNotFound, "about:blank")
		})
	}
}

type realmNotification struct {
	NotificationID string   `json:"notification_id"`
	Kind           string   `json:"kind"`
	Member         *userRef `json:"member"`
	PromotedBy     *userRef `json:"promoted_by"`
	DemotedBy      *userRef `json:"demoted_by"`
	RemovedBy      *userRef `json:"removed_by"`
	RevokedBy      *userRef `json:"revoked_by"`
	Read           bool     `json:"read"`
}

func realmNotifications(t *testing.T, app *apitest.App, realm apitest.Realm, token string) []realmNotification {
	t.Helper()

	var got struct {
		Items []realmNotification `json:"items"`
	}

	app.Get(t, realm.Path+"/notifications", token).AssertJSON(t, http.StatusOK, &got)

	return got.Items
}

// Every Operator hears about each promotion and demotion, newest first,
// as soon as it is made: the Notification is raised in the same
// transaction (ADR-0030).
func TestEveryOperatorIsNotifiedOfPromotionsAndDemotions(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	carla := app.RegisterIn(t, costas, "https://issuer.example", "carla")
	anaID, beaID, carlaID := userID(t, app, ana), userID(t, app, bea), userID(t, app, carla)

	if got := realmNotifications(t, app, costas, ana); len(got) != 0 {
		t.Fatalf("notifications = %+v, want none: founding a Realm notifies nobody", got)
	}

	app.Put(t, costas.Path+"/operators/"+beaID, ana, nil).AssertStatus(t, http.StatusNoContent)
	app.Put(t, costas.Path+"/operators/"+beaID, ana, nil).AssertStatus(t, http.StatusNoContent)
	app.Put(t, costas.Path+"/operators/"+carlaID, bea, nil).AssertStatus(t, http.StatusNoContent)
	app.Do(t, http.MethodDelete, costas.Path+"/operators/"+carlaID, ana, nil).AssertStatus(t, http.StatusNoContent)

	for name, token := range map[string]string{"ana": ana, "bea": bea} {
		got := realmNotifications(t, app, costas, token)

		if len(got) != 3 {
			t.Fatalf("%s's notifications = %+v, want three: promoting again notifies nobody", name, got)
		}

		demoted, carlaPromoted, beaPromoted := got[0], got[1], got[2]

		if demoted.Kind != "OPERATOR_DEMOTED" || demoted.Member == nil || demoted.Member.UserID != carlaID ||
			demoted.DemotedBy == nil || demoted.DemotedBy.UserID != anaID || demoted.DemotedBy.DisplayName != "Ana" ||
			demoted.PromotedBy != nil || demoted.Read {
			t.Errorf("%s's newest = %+v, want Carla demoted by Ana, unread", name, demoted)
		}

		if carlaPromoted.Kind != "OPERATOR_PROMOTED" || carlaPromoted.Member.UserID != carlaID ||
			carlaPromoted.PromotedBy == nil || carlaPromoted.PromotedBy.UserID != beaID {
			t.Errorf("%s's second = %+v, want Carla promoted by Bea", name, carlaPromoted)
		}

		if beaPromoted.Kind != "OPERATOR_PROMOTED" || beaPromoted.Member.UserID != beaID ||
			beaPromoted.PromotedBy.UserID != anaID || beaPromoted.DemotedBy != nil || beaPromoted.RemovedBy != nil {
			t.Errorf("%s's oldest = %+v, want Bea promoted by Ana", name, beaPromoted)
		}
	}

	// Carla is no longer an Operator, so she no longer sees them.
	app.Get(t, costas.Path+"/notifications", carla).
		AssertProblem(t, http.StatusForbidden, "/problems/operator-required")
}

// Read state is per Operator: marking one read leaves it unread for the
// others.
func TestAnOperatorMarksARealmNotificationReadForThemselvesOnly(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	app.Put(t, costas.Path+"/operators/"+userID(t, app, bea), ana, nil).AssertStatus(t, http.StatusNoContent)
	id := realmNotifications(t, app, costas, ana)[0].NotificationID

	var read realmNotification
	app.Post(t, costas.Path+"/notifications/"+id+"/read", ana, nil).AssertJSON(t, http.StatusOK, &read)

	if read.NotificationID != id || !read.Read || read.Kind != "OPERATOR_PROMOTED" || read.PromotedBy == nil ||
		read.PromotedBy.DisplayName != "Ana" {
		t.Errorf("read = %+v, want the promotion, read, naming its promoter", read)
	}

	app.Post(t, costas.Path+"/notifications/"+id+"/read", ana, nil).AssertJSON(t, http.StatusOK, &read)

	if got := realmNotifications(t, app, costas, ana); !got[0].Read {
		t.Errorf("ana's = %+v, want read", got)
	}

	if got := realmNotifications(t, app, costas, bea); got[0].Read {
		t.Errorf("bea's = %+v, want still unread", got)
	}
}

// Rebuilding the folds from the event store gives back the Operators and
// the Realm Notifications with their read state.
func TestRebuildingKeepsOperatorsAndRealmNotifications(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	beaID := userID(t, app, bea)
	app.Put(t, costas.Path+"/operators/"+beaID, ana, nil).AssertStatus(t, http.StatusNoContent)
	app.Do(t, http.MethodDelete, costas.Path+"/operators/"+userID(t, app, ana), bea, nil).
		AssertStatus(t, http.StatusNoContent)
	id := realmNotifications(t, app, costas, bea)[1].NotificationID
	app.Post(t, costas.Path+"/notifications/"+id+"/read", bea, nil).AssertJSON(t, http.StatusOK, &realmNotification{})
	admittedBefore, notifiedBefore := admissions(t, app, costas, bea), realmNotifications(t, app, costas, bea)

	app.Rebuild(t)

	admittedAfter, notifiedAfter := admissions(t, app, costas, bea), realmNotifications(t, app, costas, bea)

	if len(admittedAfter) != len(admittedBefore) || admittedAfter[0].IsOperator || !admittedAfter[1].IsOperator {
		t.Errorf("admissions after rebuild = %+v, want %+v", admittedAfter, admittedBefore)
	}

	if len(notifiedAfter) != 2 || notifiedAfter[0].Kind != notifiedBefore[0].Kind || notifiedAfter[0].Read ||
		notifiedAfter[1].NotificationID != id || !notifiedAfter[1].Read {
		t.Errorf("notifications after rebuild = %+v, want %+v", notifiedAfter, notifiedBefore)
	}
}

// Realm Notifications and Household Notifications are kept apart: neither
// list shows the other's, and neither can be marked read through the
// other's path.
func TestRealmAndHouseholdNotificationsAreApart(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	bea := app.Register(t, "https://issuer.example", "bea")
	founder := app.TokenFor("https://founder.example", apitest.RealmID) // RealmID's first Operator
	home := createHousehold(t, app, ana, "Home").HouseholdID
	app.Post(t, "/api/redemptions", bea,
		map[string]string{"invitation_code": issueInvitation(t, app, ana, home).Code}).
		AssertJSON(t, http.StatusCreated, &redemption{})
	app.Drain(t)
	app.Put(t, apitest.RealmPath+"/operators/"+userID(t, app, ana), founder, nil).AssertStatus(t, http.StatusNoContent)

	realm := realmNotifications(t, app, app.DefaultRealm(), ana)

	var household struct {
		Items []realmNotification `json:"items"`
	}

	householdPath := apitest.RealmPath + "/households/" + home
	app.Get(t, householdPath+"/notifications", ana).AssertJSON(t, http.StatusOK, &household)

	if len(realm) != 1 || realm[0].Kind != "OPERATOR_PROMOTED" {
		t.Fatalf("realm notifications = %+v, want only Ana's promotion", realm)
	}

	if len(household.Items) != 1 || household.Items[0].Kind != "MEMBER_JOINED" {
		t.Fatalf("household notifications = %+v, want only Bea joining", household.Items)
	}

	for name, path := range map[string]string{
		"a realm notification through the household": householdPath + "/notifications/" + realm[0].NotificationID,
		"a household notification through the realm": apitest.RealmPath + "/notifications/" +
			household.Items[0].NotificationID,
		"an unknown notification": apitest.RealmPath + "/notifications/" + uuid.NewString(),
	} {
		t.Run(name, func(t *testing.T) {
			app.Post(t, path+"/read", ana, nil).AssertProblem(t, http.StatusNotFound, "about:blank")
		})
	}
}

// Every Operator-only operation of this ticket answers a non-Operator
// admitted to the Realm 403, and changes nothing.
func TestOnlyAnOperatorManagesAdmissionsAndOperators(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.RegisterIn(t, costas, "https://issuer.example", "bea")
	beaID, anaID := userID(t, app, bea), userID(t, app, ana)

	for name, send := range map[string]func() *apitest.Response{
		"listAdmissions": func() *apitest.Response { return app.Get(t, costas.Path+"/admissions", bea) },
		"promoteOperator": func() *apitest.Response {
			return app.Put(t, costas.Path+"/operators/"+beaID, bea, nil)
		},
		"demoteOperator": func() *apitest.Response {
			return app.Do(t, http.MethodDelete, costas.Path+"/operators/"+anaID, bea, nil)
		},
		"listRealmNotifications": func() *apitest.Response { return app.Get(t, costas.Path+"/notifications", bea) },
		"markRealmNotificationRead": func() *apitest.Response {
			return app.Post(t, costas.Path+"/notifications/"+uuid.NewString()+"/read", bea, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			send().AssertProblem(t, http.StatusForbidden, "/problems/operator-required")
		})
	}

	got := admissions(t, app, costas, ana)
	if len(got) != 2 || !got[0].IsOperator || got[1].IsOperator {
		t.Errorf("admissions = %+v, want Ana still the only Operator", got)
	}
}
