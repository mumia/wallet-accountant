//go:build integration

package http_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// The Realms contract (ticket 01 of .scratch/realms) is wired before it is
// built: every new operation, and naming a Realm when redeeming a code,
// answers 501 until its ticket lands. Each ticket deletes its cases here.
func TestRealmOperationsAnswerNotImplementedYet(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	token := app.Register(t, "https://issuer.example", "alice")
	base := apitest.RealmPath
	anID := uuid.NewString()

	for name, send := range map[string]func() *apitest.Response{
		"createRegistration with realm_name (02)": func() *apitest.Response {
			return app.Post(t, "/api/registrations", app.TokenFor("https://issuer.example", "bea"), map[string]string{
				"invitation_code": app.SeedInvitation(t), "display_name": "Bea", "realm_name": "The Silvas",
			})
		},
		"createRedemption with realm_name (02)": func() *apitest.Response {
			return app.Post(t, "/api/redemptions", token, map[string]string{
				"invitation_code": app.SeedInvitation(t), "realm_name": "The Silvas",
			})
		},
		"listRealms (03)": func() *apitest.Response { return app.Get(t, "/api/realms", token) },
		"getRealm (03)":   func() *apitest.Response { return app.Get(t, base, token) },
		"changeRealm (03)": func() *apitest.Response {
			return app.Patch(t, base, token, map[string]string{"name": "The Silvas"})
		},
		"promoteOperator (04)": func() *apitest.Response {
			return app.Put(t, base+"/operators/"+anID, token, nil)
		},
		"demoteOperator (04)": func() *apitest.Response {
			return app.Do(t, http.MethodDelete, base+"/operators/"+anID, token, nil)
		},
		"listRealmNotifications (04)": func() *apitest.Response {
			return app.Get(t, base+"/notifications", token)
		},
		"markRealmNotificationRead (04)": func() *apitest.Response {
			return app.Post(t, base+"/notifications/"+anID+"/read", token, nil)
		},
		"createRealmInvitation (05)": func() *apitest.Response {
			return app.Post(t, base+"/invitations", token, nil)
		},
		"listRealmInvitations (05)": func() *apitest.Response {
			return app.Get(t, base+"/invitations", token)
		},
		"revokeRealmInvitation (05)": func() *apitest.Response {
			return app.Do(t, http.MethodDelete, base+"/invitations/"+anID, token, nil)
		},
		"listAdmissions (04)": func() *apitest.Response {
			return app.Get(t, base+"/admissions", token)
		},
		"revokeAdmission (06)": func() *apitest.Response {
			return app.Do(t, http.MethodDelete, base+"/admissions/"+anID, token, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			send().AssertProblem(t, http.StatusNotImplemented, "/problems/not-implemented")
		})
	}
}

// createRedemption replaces createMembership: POST /memberships is gone.
func TestJoiningThroughMembershipsIsGone(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	alice := app.Register(t, "https://issuer.example", "alice")
	bob := app.Register(t, "https://issuer.example", "bob")
	home := createHousehold(t, app, alice, "Home")

	res := app.Post(t, "/api/memberships", bob,
		map[string]string{"invitation_code": issueInvitation(t, app, alice, home.HouseholdID).Code})
	res.AssertStatus(t, http.StatusNotFound)
}
