//go:build integration

package http_test

import (
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// The contract for creating an account from an Invitation (ticket 01 of
// .scratch/invite-creates-account) is wired before it is built: each new
// operation, and redeeming without a code, answers 501 until its ticket
// lands, which deletes its cases here. The two operations that need no token
// are called without one, so a 401 would fail their cases.
func TestInvitationAccountOperationsAnswerNotImplementedYet(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	alice := app.Register(t, "https://issuer.example", "alice")
	unregistered := app.TokenFor("https://issuer.example", "bea")

	for name, tc := range map[string]struct {
		path, token string
		body        map[string]string
	}{
		"createInvitationLookup (02)": {
			path: "/api/invitation-lookups", body: map[string]string{"code": "a-code"},
		},
		"createInvitationAccount (02, 04)": {
			path: "/api/invitation-accounts",
			body: map[string]string{"code": "a-code", "email": "bea@example.com", "display_name": "Bea"},
		},
		"createRegistration without a code (02)": {
			path: "/api/registrations", token: unregistered, body: map[string]string{"display_name": "Bea"},
		},
		"createRedemption without a code (02)": {
			path: "/api/redemptions", token: alice, body: map[string]string{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			app.Post(t, tc.path, tc.token, tc.body).
				AssertProblem(t, http.StatusNotImplemented, "/problems/not-implemented")
		})
	}
}

// Only the new operations need no token: redeeming without a code still
// needs the identity whose claim it redeems.
func TestRedeemingWithoutACodeNeedsAToken(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)

	app.Post(t, "/api/registrations", "", map[string]string{"display_name": "Bea"}).
		AssertProblem(t, http.StatusUnauthorized, "about:blank")
	app.Post(t, "/api/redemptions", "", map[string]string{}).
		AssertProblem(t, http.StatusUnauthorized, "about:blank")
}
