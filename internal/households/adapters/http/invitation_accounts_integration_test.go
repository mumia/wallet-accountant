//go:build integration

package http_test

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/apitest"
	"github.com/mumia/wallet-accountant/internal/households/adapters/idp/idptest"
	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
)

// Creating an account from an Invitation (ADR-0031), against the in-memory
// identity provider.

const beaEmail = "bea@example.com"

func createAccount(t *testing.T, app *apitest.App, code, email, name string) *apitest.Response {
	t.Helper()

	return app.Post(t, "/api/invitation-accounts", "", map[string]string{
		"code": code, "email": email, "display_name": name,
	})
}

type invitationLookup struct {
	State                    string `json:"state"`
	AccountCreationAvailable bool   `json:"account_creation_available"`
}

func lookUp(t *testing.T, app *apitest.App, code string) invitationLookup {
	t.Helper()

	var got invitationLookup
	app.Post(t, "/api/invitation-lookups", "", map[string]string{"code": code}).AssertJSON(t, http.StatusOK, &got)

	return got
}

func assertState(t *testing.T, app *apitest.App, code, state string) {
	t.Helper()

	if got := lookUp(t, app, code); got != (invitationLookup{State: state, AccountCreationAvailable: true}) {
		t.Errorf("lookup = %+v, want %s with account creation available", got, state)
	}
}

// claimant returns a token for the last identity the application created.
func claimant(t *testing.T, app *apitest.App) string {
	t.Helper()

	users := app.IdentityProvider.Users()
	if len(users) == 0 {
		t.Fatal("no identity was created")
	}

	return app.TokenFor(apitest.Issuer, users[len(users)-1].ID)
}

func assertInvalid(t *testing.T, res *apitest.Response) {
	t.Helper()
	res.AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-invitation")
}

// registerClaimed registers without a code.
func registerClaimed(t *testing.T, app *apitest.App, token string) *apitest.Response {
	t.Helper()

	return app.Post(t, "/api/registrations", token, map[string]string{"display_name": "Bea"})
}

// householdInvitation issues an Invitation to a Household of Alice's.
func householdInvitation(t *testing.T, app *apitest.App) (alice string, home household, issued issuedInvitation) {
	t.Helper()

	alice = app.Register(t, apitest.Issuer, "alice")
	home = createHousehold(t, app, alice, "Home")

	return alice, home, issueInvitation(t, app, alice, home.HouseholdID)
}

func TestCreatingAnAccountFromAnInvitationAndJoiningWithoutTheCode(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, home, issued := householdInvitation(t, app)

	assertState(t, app, issued.Code, "OPEN")

	res := createAccount(t, app, issued.Code, beaEmail, "  Bea  ")
	res.AssertStatus(t, http.StatusAccepted)

	if len(res.Body) != 0 {
		t.Errorf("body = %s, want none", res.Body)
	}

	users := app.IdentityProvider.Users()
	if len(users) != 1 || users[0].Email != beaEmail || users[0].DisplayName != "Bea" {
		t.Fatalf("identities = %+v, want Bea's", users)
	}

	if got := app.IdentityProvider.Emails(); !slices.Equal(got, []string{beaEmail}) {
		t.Errorf("emails = %v, want one to Bea", got)
	}

	if got := app.EventActors(t, householdsapp.InvitationClaimedType); !slices.Equal(got, []string{""}) {
		t.Errorf("actors of the claim = %q, want one claim with none", got)
	}

	assertState(t, app, issued.Code, "CLAIMED_PENDING")
	app.IdentityProvider.SetCredential(users[0].ID)
	assertState(t, app, issued.Code, "CLAIMED_ACTIVE")
	createAccount(t, app, issued.Code, beaEmail, "Bea").
		AssertProblem(t, http.StatusConflict, "/problems/invitation-claimed")

	bea := claimant(t, app)

	var joined redemption
	registerClaimed(t, app, bea).AssertJSON(t, http.StatusCreated, &joined)

	if joined.Household == nil || *joined.Household != home {
		t.Errorf("joined = %+v, want %+v", joined, home)
	}

	// Redeemed: gone for everyone, and for the claimant a second time.
	assertInvalid(t, app.Post(t, "/api/invitation-lookups", "", map[string]string{"code": issued.Code}))
	assertInvalid(t, createAccount(t, app, issued.Code, beaEmail, "Bea"))
	assertInvalid(t, app.Post(t, "/api/redemptions", bea, map[string]string{}))
}

func TestABootstrapClaimStillNamesItsRealm(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	costas := app.NewRealm(t)
	code := app.BootstrapCode(t, costas)

	createAccount(t, app, code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)

	bea := claimant(t, app)
	registerClaimed(t, app, bea).AssertProblem(t, http.StatusUnprocessableEntity, "/problems/realm-name-required")

	var founded redemption
	app.Post(t, "/api/registrations", bea, map[string]string{"display_name": "Bea", "realm_name": "The Costas"}).
		AssertJSON(t, http.StatusCreated, &founded)

	if want := (realm{ID: costas.ID.String(), Name: "The Costas", IsOperator: true}); founded.Realm != want {
		t.Errorf("founded = %+v, want %+v", founded.Realm, want)
	}
}

// createRedemption without a code is for a claimant who has become a User
// some other way since.
func TestAClaimantWhoIsAlreadyAUserRedeemsWithoutTheCode(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, home, issued := householdInvitation(t, app)

	createAccount(t, app, issued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)

	bea := app.Register(t, apitest.Issuer, app.IdentityProvider.Users()[0].ID)

	var joined redemption
	app.Post(t, "/api/redemptions", bea, map[string]string{}).AssertJSON(t, http.StatusCreated, &joined)

	if joined.Household == nil || *joined.Household != home {
		t.Errorf("joined = %+v, want %+v", joined, home)
	}
}

// Every kind of Invitation refuses anyone but its claimant like an unknown
// code, and changes nothing.
func TestAClaimedInvitationIsInvalidToAnyoneElse(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, _, toHousehold := householdInvitation(t, app)
	costas := app.NewRealm(t)
	bob := app.Register(t, apitest.Issuer, "bob")

	recovery, err := app.RunBootstrap(t, "--realm", apitest.RealmID)
	if err != nil || !recovery.Recovery {
		t.Fatalf("recovery code: %+v, %v", recovery, err)
	}

	i := 0

	for name, code := range map[string]string{
		"bootstrap": app.BootstrapCode(t, costas), "recovery": recovery.Code,
		"realm": app.SeedInvitation(t), "household": toHousehold.Code,
	} {
		i++
		createAccount(t, app, code, fmt.Sprintf("claimant%d@example.com", i), "Bea").AssertStatus(t, http.StatusAccepted)

		before := app.EventCount(t)

		t.Run(name, func(t *testing.T) {
			assertInvalid(t, join(app, t, bob, code))
			assertInvalid(t, app.Post(t, "/api/registrations", app.TokenFor(apitest.Issuer, "carol"),
				map[string]string{"invitation_code": code, "display_name": "Carol", "realm_name": "Carol's"}))
		})

		if got := app.EventCount(t); got != before {
			t.Errorf("%s: %d events recorded by refusals", name, got-before)
		}
	}
}

func TestRedeemingWithoutACodeOrAClaim(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	alice := app.Register(t, apitest.Issuer, "alice")

	assertInvalid(t, app.Post(t, "/api/redemptions", alice, map[string]string{}))
	assertInvalid(t, registerClaimed(t, app, app.TokenFor(apitest.Issuer, "bea")))

	// It still needs the identity whose claim it redeems.
	registerClaimed(t, app, "").AssertProblem(t, http.StatusUnauthorized, "about:blank")
	app.Post(t, "/api/redemptions", "", map[string]string{}).AssertProblem(t, http.StatusUnauthorized, "about:blank")
}

func TestAClaimEndsWithARevocationOrTheExpiry(t *testing.T) {
	t.Parallel()

	for name, end := range map[string]func(t *testing.T, app *apitest.App, clock *settableClock, alice string, home household, inv issuedInvitation){
		"revoked": func(t *testing.T, app *apitest.App, _ *settableClock, alice string, home household, inv issuedInvitation) {
			t.Helper()
			revokeInvitation(t, app, alice, home.HouseholdID, inv.InvitationID)
		},
		"expired": func(t *testing.T, _ *apitest.App, clock *settableClock, _ string, _ household, inv issuedInvitation) {
			t.Helper()
			clock.set(inv.ExpiresAt)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// The API gives expires_at in whole seconds.
			clock := newSettableClock(time.Now().Truncate(time.Second))
			app := apitest.Start(t, apitest.WithClock(clock.Now))
			alice, home, issued := householdInvitation(t, app)

			createAccount(t, app, issued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
			clock.set(issued.ExpiresAt.Add(-time.Second))
			assertState(t, app, issued.Code, "CLAIMED_PENDING")

			end(t, app, clock, alice, home, issued)

			assertInvalid(t, registerClaimed(t, app, claimant(t, app)))
			assertInvalid(t, createAccount(t, app, issued.Code, beaEmail, "Bea"))
			assertInvalid(t, app.Post(t, "/api/invitation-lookups", "", map[string]string{"code": issued.Code}))

			if got := app.IdentityProvider.Emails(); len(got) != 1 {
				t.Errorf("emails = %v, want only the first", got)
			}
		})
	}
}

// Two people with one code: the database lets one claim it, and the other
// never reaches the provider.
func TestOfTwoConcurrentClaimsOnlyOneCreatesAnIdentity(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, _, issued := householdInvitation(t, app)

	resume := app.PauseStream(t, uuid.MustParse(issued.InvitationID))
	first := send(func() *apitest.Response { return createAccount(t, app, issued.Code, beaEmail, "Bea") })
	second := send(func() *apitest.Response { return createAccount(t, app, issued.Code, "eve@example.com", "Eve") })
	app.AwaitLocked(t, 2, nil)
	resume()

	a, b := <-first, <-second
	if a.Status != http.StatusAccepted {
		a, b = b, a
	}

	a.AssertStatus(t, http.StatusAccepted)
	b.AssertProblem(t, http.StatusConflict, "/problems/invitation-claimed")

	if got := app.IdentityProvider.CreateCalls(); got != 1 {
		t.Errorf("CreateUser was called %d times, want once", got)
	}

	if got := app.EventData(t, householdsapp.InvitationClaimedType); len(got) != 1 {
		t.Errorf("claims = %v, want one", got)
	}
}

// Someone else with the code can't put their email on a claim whose
// identity is still being created.
func TestAResumeWhileTheIdentityIsBeingCreatedCreatesNothing(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, _, issued := householdInvitation(t, app)

	creating, proceed := make(chan struct{}), make(chan struct{})

	app.IdentityProvider.BeforeCreate(func() {
		creating <- struct{}{}
		<-proceed
	})

	first := send(func() *apitest.Response { return createAccount(t, app, issued.Code, beaEmail, "Bea") })

	select {
	case <-creating:
	case <-time.After(10 * time.Second):
		t.Fatal("no identity is being created")
	}

	createAccount(t, app, issued.Code, "eve@example.com", "Eve").AssertStatus(t, http.StatusAccepted)
	close(proceed)
	(<-first).AssertStatus(t, http.StatusAccepted)

	if got := app.IdentityProvider.Emails(); !slices.Equal(got, []string{beaEmail}) {
		t.Errorf("emails = %v, want one to Bea", got)
	}
}

func TestATakenLoginNameClaimsNothing(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, _, issued := householdInvitation(t, app)
	app.IdentityProvider.AddUser(idptest.User{ID: "someone", Email: beaEmail})

	before := app.EventCount(t)
	createAccount(t, app, issued.Code, beaEmail, "Bea").
		AssertProblem(t, http.StatusConflict, "/problems/login-name-taken")

	if got := app.EventCount(t); got != before {
		t.Errorf("%d events recorded, want none", got-before)
	}

	assertState(t, app, issued.Code, "OPEN")
}

// The login name can be taken between the check and the creation: the claim
// is released, and the code works again at once.
func TestALoginNameTakenMeanwhileReleasesTheClaim(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, _, issued := householdInvitation(t, app)

	app.IdentityProvider.BeforeCreate(func() {
		app.IdentityProvider.AddUser(idptest.User{ID: "someone", Email: beaEmail})
	})
	createAccount(t, app, issued.Code, beaEmail, "Bea").
		AssertProblem(t, http.StatusConflict, "/problems/login-name-taken")
	app.IdentityProvider.BeforeCreate(nil)

	if got := app.EventData(t, householdsapp.InvitationClaimReleasedType); len(got) != 1 {
		t.Errorf("released claims = %v, want one", got)
	}

	assertState(t, app, issued.Code, "OPEN")
	createAccount(t, app, issued.Code, "bea2@example.com", "Bea").AssertStatus(t, http.StatusAccepted)
	registerClaimed(t, app, claimant(t, app)).AssertStatus(t, http.StatusCreated)
}

func TestResumingSendsTheEmailToTheAddressGivenFirst(t *testing.T) {
	t.Parallel()

	start := time.Now()
	clock := newSettableClock(start)
	app := apitest.Start(t, apitest.WithClock(clock.Now))
	_, _, issued := householdInvitation(t, app)
	resume := func() {
		t.Helper()
		createAccount(t, app, issued.Code, "eve@example.com", "Eve").AssertStatus(t, http.StatusAccepted)
	}
	assertEmails := func(want ...string) {
		t.Helper()

		if got := app.IdentityProvider.Emails(); !slices.Equal(got, want) {
			t.Errorf("emails = %v, want %v", got, want)
		}
	}

	createAccount(t, app, issued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)

	clock.set(start.Add(time.Minute - time.Second))
	resume()
	assertEmails(beaEmail) // within the minute: nothing sent

	clock.set(start.Add(time.Minute))
	resume()
	assertEmails(beaEmail, beaEmail)

	clock.set(start.Add(2*time.Minute - time.Second))
	resume()
	assertEmails(beaEmail, beaEmail) // the minute starts again with each email

	users := app.IdentityProvider.Users()
	if len(users) != 1 || users[0].Email != beaEmail || users[0].DisplayName != "Bea" {
		t.Errorf("identities = %+v, want only Bea's, unchanged", users)
	}
}

// A provider failure leaves the claim, and the same request retried at once
// finishes the job. What it retries depends on how far it got.
func TestAProviderFailureLeavesTheClaimForARetry(t *testing.T) {
	t.Parallel()

	failure := errors.New("connection refused")

	for name, tc := range map[string]struct {
		fail func(p *idptest.Provider)
		// wantEmail is who the identity belongs to after a retry with
		// another email.
		wantEmail string
	}{
		"before the identity was created": {
			fail: func(p *idptest.Provider) {
				p.BeforeCreate(func() { p.Fail(failure) })
			},
			wantEmail: "bea2@example.com",
		},
		"before the email was sent": {
			fail:      func(p *idptest.Provider) { p.FailEmails(failure) },
			wantEmail: beaEmail,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app := apitest.Start(t)
			_, _, issued := householdInvitation(t, app)

			tc.fail(app.IdentityProvider)
			createAccount(t, app, issued.Code, beaEmail, "Bea").
				AssertProblem(t, http.StatusServiceUnavailable, "/problems/identity-provider-unavailable")
			app.IdentityProvider.BeforeCreate(nil)
			app.IdentityProvider.Fail(nil)
			app.IdentityProvider.FailEmails(nil)

			assertState(t, app, issued.Code, "CLAIMED_PENDING")
			createAccount(t, app, issued.Code, "bea2@example.com", "Bea").AssertStatus(t, http.StatusAccepted)

			if got := app.IdentityProvider.Emails(); !slices.Equal(got, []string{tc.wantEmail}) {
				t.Errorf("emails = %v, want one to %s", got, tc.wantEmail)
			}

			if got := app.EventData(t, householdsapp.InvitationClaimedType); len(got) != 1 {
				t.Errorf("claims = %v, want one", got)
			}
		})
	}
}

func TestAProviderThatIsDownFailsALookupOnlyOfAClaimedInvitation(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, _, issued := householdInvitation(t, app)

	app.IdentityProvider.Fail(errors.New("connection refused"))
	assertState(t, app, issued.Code, "OPEN")
	createAccount(t, app, issued.Code, beaEmail, "Bea").
		AssertProblem(t, http.StatusServiceUnavailable, "/problems/identity-provider-unavailable")
	assertState(t, app, issued.Code, "OPEN") // the login name check failed: nothing claimed

	app.IdentityProvider.Fail(nil)
	createAccount(t, app, issued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)

	app.IdentityProvider.Fail(errors.New("connection refused"))
	app.Post(t, "/api/invitation-lookups", "", map[string]string{"code": issued.Code}).
		AssertProblem(t, http.StatusServiceUnavailable, "/problems/identity-provider-unavailable")
}

func TestWithoutProvisioningNoAccountIsCreated(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t, apitest.WithoutAccountCreation())
	_, _, issued := householdInvitation(t, app)

	if got := lookUp(t, app, issued.Code); got != (invitationLookup{State: "OPEN"}) {
		t.Errorf("lookup = %+v, want OPEN and no account creation", got)
	}

	createAccount(t, app, issued.Code, beaEmail, "Bea").
		AssertProblem(t, http.StatusConflict, "/problems/account-creation-unavailable")
	// Only the holder of a valid code learns that.
	assertInvalid(t, createAccount(t, app, "guess", beaEmail, "Bea"))

	register(app, t, app.TokenFor(apitest.Issuer, "bea"), issued.Code).AssertStatus(t, http.StatusCreated)
}

func TestInvalidRequestsForAnAccount(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, _, issued := householdInvitation(t, app)

	assertInvalid(t, createAccount(t, app, "guess", beaEmail, "Bea"))
	assertInvalid(t, app.Post(t, "/api/invitation-lookups", "", map[string]string{"code": "guess"}))
	createAccount(t, app, issued.Code, beaEmail, "   ").
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-user")
	createAccount(t, app, issued.Code, "not-an-email", "Bea").AssertProblem(t, http.StatusBadRequest, "about:blank")
	assertState(t, app, issued.Code, "OPEN")
}

// A new bootstrap code replaces the claim with the code it was made with,
// so a claim under a mistyped email doesn't block the Realm.
func TestReissuingABootstrapCodeEndsItsClaim(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	costas := app.NewRealm(t)

	createAccount(t, app, app.BootstrapCode(t, costas), "mistyped@example.com", "Bea").AssertStatus(t, http.StatusAccepted)
	mistyped := claimant(t, app)

	reissued, err := app.RunBootstrap(t, "--realm", costas.ID.String())
	if err != nil {
		t.Fatal(err)
	}

	assertState(t, app, reissued.Code, "OPEN")
	assertInvalid(t, app.Post(t, "/api/registrations", mistyped,
		map[string]string{"display_name": "Bea", "realm_name": "The Costas"}))
	createAccount(t, app, reissued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
}

func TestAClaimSurvivesARebuild(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, _, toHousehold := householdInvitation(t, app)
	toRealm := app.SeedInvitation(t)

	createAccount(t, app, toHousehold.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
	bea := claimant(t, app)
	createAccount(t, app, toRealm, "carol@example.com", "Carol").AssertStatus(t, http.StatusAccepted)
	carol := claimant(t, app)

	app.Rebuild(t)

	assertState(t, app, toHousehold.Code, "CLAIMED_PENDING")
	assertState(t, app, toRealm, "CLAIMED_PENDING")
	registerClaimed(t, app, bea).AssertStatus(t, http.StatusCreated)
	registerClaimed(t, app, carol).AssertStatus(t, http.StatusCreated)
}

// The email and the display name go only to the provider: not to the event
// store, the logs or the traces, not even when the provider fails.
func TestTheEmailIsNeverRecordedOrLogged(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	_, _, issued := householdInvitation(t, app)

	const email, name = "very-private@example.com", "Very Private Name"

	createAccount(t, app, issued.Code, "very-private@", name).AssertStatus(t, http.StatusBadRequest)
	app.IdentityProvider.FailEmails(errors.New("smtp down"))
	createAccount(t, app, issued.Code, email, name).AssertStatus(t, http.StatusServiceUnavailable)
	app.IdentityProvider.FailEmails(nil)
	createAccount(t, app, issued.Code, email, name).AssertStatus(t, http.StatusAccepted)

	recorded := strings.Join(app.AllEvents(t), "\n")
	logs := fmt.Sprint(app.Logs.Records(t))

	var telemetry strings.Builder
	for _, r := range app.OTLPLogs.Records() {
		fmt.Fprint(&telemetry, r.Body(), r)
	}

	for _, s := range app.Spans.GetSpans() {
		fmt.Fprint(&telemetry, s.Name, s.Attributes, s.Events, s.Status)
	}

	if !strings.Contains(logs, "smtp down") {
		t.Error("the provider's failure was not logged")
	}

	for where, text := range map[string]string{"events": recorded, "logs": logs, "telemetry": telemetry.String()} {
		for _, private := range []string{"very-private", name, issued.Code} {
			if strings.Contains(text, private) {
				t.Errorf("%s hold %q", where, private)
			}
		}
	}
}
