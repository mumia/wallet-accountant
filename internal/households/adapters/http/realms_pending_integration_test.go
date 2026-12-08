//go:build integration

package http_test

import (
	"net/http"
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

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
