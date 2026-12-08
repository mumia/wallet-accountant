//go:build integration

package http_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

func realmInvitationsPath(r apitest.Realm) string { return r.Path + "/invitations" }

func issueRealmInvitation(t *testing.T, app *apitest.App, token string, r apitest.Realm) issuedInvitation {
	t.Helper()

	var issued issuedInvitation
	app.Post(t, realmInvitationsPath(r), token, nil).AssertJSON(t, http.StatusCreated, &issued)

	return issued
}

func listRealmInvitations(t *testing.T, app *apitest.App, token string, r apitest.Realm) invitationList {
	t.Helper()

	var list invitationList
	app.Get(t, realmInvitationsPath(r), token).AssertJSON(t, http.StatusOK, &list)

	return list
}

func meID(t *testing.T, app *apitest.App, token string) string {
	t.Helper()

	var me struct {
		UserID string `json:"user_id"`
	}
	app.Get(t, "/api/me", token).AssertJSON(t, http.StatusOK, &me)

	return me.UserID
}

func TestAnOperatorIssuesRealmInvitationsThenListsThem(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	clock := newSettableClock(start)
	app := apitest.Start(t, apitest.WithClock(clock.Now))
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")

	first := issueRealmInvitation(t, app, ana, costas)

	if first.InvitationID == "" || first.Code == "" {
		t.Fatalf("issued = %+v, want an ID and a code", first)
	}

	if want := start.Add(24 * time.Hour); !first.ExpiresAt.Equal(want) {
		t.Errorf("expires_at = %s, want %s", first.ExpiresAt, want)
	}

	clock.add(time.Minute)
	second := issueRealmInvitation(t, app, ana, costas)

	if second.InvitationID == first.InvitationID || second.Code == first.Code {
		t.Fatalf("second issue %+v reused the first %+v: each issue is a new Invitation", second, first)
	}

	res := app.Get(t, realmInvitationsPath(costas), ana)
	if strings.Contains(string(res.Body), first.Code) || strings.Contains(string(res.Body), second.Code) ||
		strings.Contains(string(res.Body), `"code"`) {
		t.Errorf("the list shows a code: %s", res.Body)
	}

	var list invitationList
	res.AssertJSON(t, http.StatusOK, &list)

	operator := userRef{UserID: meID(t, app, ana), DisplayName: "Ana"}
	want := []invitation{
		{InvitationID: first.InvitationID, IssuedBy: operator, IssuedAt: start, ExpiresAt: start.Add(24 * time.Hour)},
		{
			InvitationID: second.InvitationID, IssuedBy: operator,
			IssuedAt: start.Add(time.Minute), ExpiresAt: start.Add(time.Minute + 24*time.Hour),
		},
	}

	if len(list.Items) != len(want) {
		t.Fatalf("list = %+v, want %+v", list.Items, want)
	}

	for i := range want {
		got := list.Items[i]
		if got.InvitationID != want[i].InvitationID || got.IssuedBy != want[i].IssuedBy ||
			!got.IssuedAt.Equal(want[i].IssuedAt) || !got.ExpiresAt.Equal(want[i].ExpiresAt) {
			t.Errorf("item %d = %+v, want %+v", i, got, want[i])
		}
	}

	if kinds := app.EventData(t, "io.walletaccountant.households.invitation.issued.v1"); !containsKind(kinds, "realm") {
		t.Errorf("invitation.issued data = %v, want one of kind realm", kinds)
	}
}

func containsKind(data []string, kind string) bool {
	for _, d := range data {
		if strings.Contains(d, `"kind": "`+kind+`"`) {
			return true
		}
	}

	return false
}

func TestOnlyAnOperatorManagesRealmInvitations(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana") // admitted to RealmID's Realm, not its Operator
	r := app.DefaultRealm()
	before := len(app.EventData(t, "io.walletaccountant.households.invitation.issued.v1"))

	for name, send := range map[string]func() *apitest.Response{
		"create": func() *apitest.Response { return app.Post(t, realmInvitationsPath(r), ana, nil) },
		"list":   func() *apitest.Response { return app.Get(t, realmInvitationsPath(r), ana) },
		"revoke": func() *apitest.Response {
			return app.Do(t, http.MethodDelete, realmInvitationsPath(r)+"/019a8b2c-0000-7000-8000-0000000000ff", ana, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			send().AssertProblem(t, http.StatusForbidden, "/problems/operator-required")
		})
	}

	if after := len(app.EventData(t, "io.walletaccountant.households.invitation.issued.v1")); after != before {
		t.Errorf("invitation.issued events: %d, want still %d", after, before)
	}
}

func TestARealmCodeAdmitsToTheRealmAlone(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	want := realm{ID: costas.ID.String(), Name: "The Costas"}

	t.Run("registering", func(t *testing.T) {
		bea := app.TokenFor("https://issuer.example", "bea")

		var got redemption
		app.Post(t, "/api/registrations", bea, map[string]string{
			"invitation_code": issueRealmInvitation(t, app, ana, costas).Code, "display_name": "Bea",
		}).AssertJSON(t, http.StatusCreated, &got)

		if got.Realm != want || got.Household != nil {
			t.Errorf("redeemed = %+v, want the Realm %+v and no Household", got, want)
		}

		assertInNoHousehold(t, app, bea, costas)
	})

	t.Run("redeeming", func(t *testing.T) {
		carla := app.Register(t, "https://issuer.example", "carla")

		var got redemption
		join(app, t, carla, issueRealmInvitation(t, app, ana, costas).Code).AssertJSON(t, http.StatusCreated, &got)

		if got.Realm != want || got.Household != nil {
			t.Errorf("redeemed = %+v, want the Realm %+v and no Household", got, want)
		}

		var realms realmList
		app.Get(t, "/api/realms", carla).AssertJSON(t, http.StatusOK, &realms)

		if len(realms.Items) != 2 || realms.Items[1] != want {
			t.Errorf("Carla's Realms = %+v, want the Costas second", realms.Items)
		}

		assertInNoHousehold(t, app, carla, costas)
	})

	if list := listRealmInvitations(t, app, ana, costas); len(list.Items) != 0 {
		t.Errorf("open Invitations after both were redeemed: %+v, want none", list.Items)
	}
}

// assertInNoHousehold checks the caller is admitted to the Realm, where
// they belong to no Household: a Realm code grants no membership.
func assertInNoHousehold(t *testing.T, app *apitest.App, token string, r apitest.Realm) {
	t.Helper()

	var list struct {
		Items []household `json:"items"`
	}
	app.Get(t, r.Path+"/households", token).AssertJSON(t, http.StatusOK, &list)

	if len(list.Items) != 0 {
		t.Errorf("Households in %s = %+v, want none", r.ID, list.Items)
	}
}

func TestRedeemingARealmCodeWhenAlreadyAdmittedLeavesItUnused(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	issued := issueRealmInvitation(t, app, ana, costas)

	join(app, t, ana, issued.Code).AssertProblem(t, http.StatusConflict, "/problems/already-admitted")

	if list := listRealmInvitations(t, app, ana, costas); len(list.Items) != 1 ||
		list.Items[0].InvitationID != issued.InvitationID {
		t.Fatalf("open Invitations after the refusal: %+v, want %s still open", list.Items, issued.InvitationID)
	}

	bea := app.Register(t, "https://issuer.example", "bea")
	join(app, t, bea, issued.Code).AssertJSON(t, http.StatusCreated, &redemption{})
}

func TestAnyOperatorRevokesARealmInvitation(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	bea := app.Register(t, "https://issuer.example", "bea")
	join(app, t, bea, issueRealmInvitation(t, app, ana, costas).Code).AssertJSON(t, http.StatusCreated, &redemption{})
	app.Put(t, costas.Path+"/operators/"+userID(t, app, bea), ana, nil).AssertStatus(t, http.StatusNoContent)

	revoked := issueRealmInvitation(t, app, ana, costas)
	kept := issueRealmInvitation(t, app, ana, costas)

	app.Do(t, http.MethodDelete, realmInvitationsPath(costas)+"/"+revoked.InvitationID, bea, nil).
		AssertStatus(t, http.StatusNoContent)

	if list := listRealmInvitations(t, app, ana, costas); len(list.Items) != 1 ||
		list.Items[0].InvitationID != kept.InvitationID {
		t.Errorf("after Bea revoked %s: %+v, want only %s", revoked.InvitationID, list.Items, kept.InvitationID)
	}

	carla := app.TokenFor("https://issuer.example", "carla")
	revokedProblem := app.Post(t, "/api/registrations", carla,
		map[string]string{"invitation_code": revoked.Code, "display_name": "Carla"}).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-invitation")
	unknownProblem := app.Post(t, "/api/registrations", carla,
		map[string]string{"invitation_code": "no-such-code", "display_name": "Carla"}).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-invitation")

	if revokedProblem != unknownProblem {
		t.Errorf("revoked code got %+v, unknown code %+v: want the same problem", revokedProblem, unknownProblem)
	}
}

func TestRevokingARealmInvitationThatIsNotOpenIsNotFound(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	clock := newSettableClock(start)
	app := apitest.Start(t, apitest.WithClock(clock.Now))
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	revoked := issueRealmInvitation(t, app, ana, costas)
	expired := issueRealmInvitation(t, app, ana, costas)
	redeemed := issueRealmInvitation(t, app, ana, costas)
	join(app, t, app.Register(t, "https://issuer.example", "bea"), redeemed.Code).
		AssertJSON(t, http.StatusCreated, &redemption{})
	app.Do(t, http.MethodDelete, realmInvitationsPath(costas)+"/"+revoked.InvitationID, ana, nil).
		AssertStatus(t, http.StatusNoContent)

	// An Invitation to one of the Realm's Households isn't one to the Realm.
	var home household
	app.Post(t, costas.Path+"/households", ana, map[string]string{"name": "Home", "base_currency": "EUR"}).
		AssertJSON(t, http.StatusCreated, &home)

	var toHousehold issuedInvitation
	app.Post(t, costas.Path+"/households/"+home.HouseholdID+"/invitations", ana, nil).
		AssertJSON(t, http.StatusCreated, &toHousehold)

	clock.set(start.Add(24 * time.Hour))

	for name, id := range map[string]string{
		"unknown":      "019a8b2c-0000-7000-8000-0000000000ff",
		"revoked":      revoked.InvitationID,
		"redeemed":     redeemed.InvitationID,
		"expired":      expired.InvitationID,
		"to household": toHousehold.InvitationID,
	} {
		t.Run(name, func(t *testing.T) {
			app.Do(t, http.MethodDelete, realmInvitationsPath(costas)+"/"+id, ana, nil).
				AssertProblem(t, http.StatusNotFound, "about:blank")
		})
	}
}

func TestAnExpiredRealmInvitationDropsOutOfTheList(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	clock := newSettableClock(start)
	app := apitest.Start(t, apitest.WithClock(clock.Now))
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	issued := issueRealmInvitation(t, app, ana, costas)

	clock.set(start.Add(24*time.Hour - time.Second))

	if list := listRealmInvitations(t, app, ana, costas); len(list.Items) != 1 ||
		list.Items[0].InvitationID != issued.InvitationID {
		t.Fatalf("a second before expiry: %+v, want %s", list.Items, issued.InvitationID)
	}

	clock.set(start.Add(24 * time.Hour))

	if list := listRealmInvitations(t, app, ana, costas); len(list.Items) != 0 {
		t.Errorf("at expiry: %+v, want none", list.Items)
	}
}

func TestReplayingCreateRealmInvitationReturnsTheSameCode(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	key := http.Header{"Idempotency-Key": {"invite-1"}}

	var first, replay issuedInvitation
	app.DoWithHeader(t, http.MethodPost, realmInvitationsPath(costas), ana, key, nil).
		AssertJSON(t, http.StatusCreated, &first)
	app.DoWithHeader(t, http.MethodPost, realmInvitationsPath(costas), ana, key, nil).
		AssertJSON(t, http.StatusCreated, &replay)

	if replay != first {
		t.Errorf("replay = %+v, want the stored %+v", replay, first)
	}

	if list := listRealmInvitations(t, app, ana, costas); len(list.Items) != 1 {
		t.Errorf("Invitations after a replay: %+v, want only %s", list.Items, first.InvitationID)
	}
}

func TestRealmInvitationsSurviveARebuild(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	revoked := issueRealmInvitation(t, app, ana, costas)
	issueRealmInvitation(t, app, ana, costas)
	app.Do(t, http.MethodDelete, realmInvitationsPath(costas)+"/"+revoked.InvitationID, ana, nil).
		AssertStatus(t, http.StatusNoContent)

	before := listRealmInvitations(t, app, ana, costas)

	app.Rebuild(t)

	after := listRealmInvitations(t, app, ana, costas)
	if len(after.Items) != 1 || after.Items[0] != before.Items[0] {
		t.Errorf("after rebuild = %+v, want %+v", after.Items, before.Items)
	}
}
