//go:build integration

package http_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/mumia/wallet-accountant/internal/apitest"
	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/wiring"
)

// The households.unused-identities sweep (ADR-0031), against the in-memory
// identity provider.

const day = 24 * time.Hour

// sweepIdentities sweeps and checks what was deleted and who never joined.
func sweepIdentities(t *testing.T, app *apitest.App, deleted, neverJoined []string) {
	t.Helper()

	got, err := app.SweepUnusedIdentities(t.Context())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}

	if !slices.Equal(got.Deleted, deleted) || !slices.Equal(got.NeverJoined, neverJoined) {
		t.Errorf("swept %+v, want %v deleted and %v never joined", got, deleted, neverJoined)
	}
}

// lastIdentity returns the ID of the last identity the application created.
func lastIdentity(t *testing.T, app *apitest.App) string {
	t.Helper()

	users := app.IdentityProvider.Users()
	if len(users) == 0 {
		t.Fatal("no identity was created")
	}

	return users[len(users)-1].ID
}

func assertDeletionsRecorded(t *testing.T, app *apitest.App, want int) {
	t.Helper()

	if got := app.EventData(t, householdsapp.InvitationIdentityDeletedType); len(got) != want {
		t.Errorf("recorded deletions = %v, want %d", got, want)
	}
}

func startAt(t *testing.T, opts ...apitest.Option) (*apitest.App, *settableClock, time.Time) {
	t.Helper()

	start := time.Now().Truncate(time.Second)
	clock := newSettableClock(start)

	return apitest.Start(t, append(opts, apitest.WithClock(clock.Now))...), clock, start
}

func TestAnIdentityWithNoCredentialIsDeletedSevenDaysAfterTheClaim(t *testing.T) {
	t.Parallel()
	app, clock, start := startAt(t)
	_, _, toHousehold := householdInvitation(t, app)

	createAccount(t, app, toHousehold.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
	bea := lastIdentity(t, app)
	createAccount(t, app, app.SeedInvitation(t), "carol@example.com", "Carol").AssertStatus(t, http.StatusAccepted)
	carol := lastIdentity(t, app)

	clock.set(start.Add(7*day - time.Second))
	sweepIdentities(t, app, nil, nil)

	if got := app.IdentityProvider.Users(); len(got) != 2 {
		t.Fatalf("identities = %+v, want both kept", got)
	}

	clock.set(start.Add(7 * day))

	got, err := app.SweepUnusedIdentities(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	slices.Sort(got.Deleted)

	want := []string{bea, carol}
	slices.Sort(want)

	if !slices.Equal(got.Deleted, want) || len(got.NeverJoined) != 0 {
		t.Errorf("swept %+v, want %v deleted", got, want)
	}

	if got := app.IdentityProvider.Users(); len(got) != 0 {
		t.Errorf("identities = %+v, want none", got)
	}

	if got := app.EventActors(t, householdsapp.InvitationIdentityDeletedType); !slices.Equal(got, []string{"", ""}) {
		t.Errorf("actors of the deletions = %q, want two with none", got)
	}

	before := app.EventCount(t)
	sweepIdentities(t, app, nil, nil)
	app.Rebuild(t)
	sweepIdentities(t, app, nil, nil)

	if got := app.EventCount(t); got != before {
		t.Errorf("%d events recorded by sweeping again", got-before)
	}
}

func TestAnIdentityWithACredentialIsKeptAndReportedAfterThirtyDays(t *testing.T) {
	t.Parallel()
	app, clock, start := startAt(t)
	_, _, issued := householdInvitation(t, app)

	createAccount(t, app, issued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
	bea := lastIdentity(t, app)
	app.IdentityProvider.SetCredential(bea)

	clock.set(start.Add(30*day - time.Second))
	sweepIdentities(t, app, nil, nil)
	clock.set(start.Add(30 * day))
	sweepIdentities(t, app, nil, []string{bea})
	sweepIdentities(t, app, nil, []string{bea})

	if got := app.IdentityProvider.Users(); len(got) != 1 {
		t.Errorf("identities = %+v, want Bea's kept", got)
	}

	// The operator deletes it at the provider.
	if err := app.IdentityProvider.DeleteUser(t.Context(), bea); err != nil {
		t.Fatal(err)
	}

	sweepIdentities(t, app, []string{bea}, nil)
	assertDeletionsRecorded(t, app, 1)
}

func TestARevokedInvitationsIdentityWaitsSevenDaysToo(t *testing.T) {
	t.Parallel()
	app, clock, start := startAt(t)
	alice, home, issued := householdInvitation(t, app)

	createAccount(t, app, issued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
	revokeInvitation(t, app, alice, home.HouseholdID, issued.InvitationID)
	sweepIdentities(t, app, nil, nil)

	clock.set(start.Add(7 * day))
	sweepIdentities(t, app, []string{lastIdentity(t, app)}, nil)
}

// Reissuing ends the claim, and the sweep still finds its identity, before
// and after a rebuild. The new code's claim is its own.
func TestTheIdentityOfASupersededClaimIsDeleted(t *testing.T) {
	t.Parallel()

	for _, rebuild := range []bool{false, true} {
		t.Run(fmt.Sprintf("rebuild %t", rebuild), func(t *testing.T) {
			t.Parallel()
			app, clock, start := startAt(t)
			costas := app.NewRealm(t)

			createAccount(t, app, app.BootstrapCode(t, costas), "mistyped@example.com", "Bea").
				AssertStatus(t, http.StatusAccepted)
			mistyped := lastIdentity(t, app)

			reissued, err := app.RunBootstrap(t, "--realm", costas.ID.String())
			if err != nil {
				t.Fatal(err)
			}

			clock.set(start.Add(time.Hour))
			createAccount(t, app, reissued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
			bea := lastIdentity(t, app)

			if rebuild {
				app.Rebuild(t)
			}

			clock.set(start.Add(7 * day))
			sweepIdentities(t, app, []string{mistyped}, nil)
			clock.set(start.Add(7*day + time.Hour))
			sweepIdentities(t, app, []string{bea}, nil)
			assertDeletionsRecorded(t, app, 2)
		})
	}
}

// Whoever joined has a User, whatever became of their claim and Admission.
func TestIdentitiesThatJoinedAreLeftAlone(t *testing.T) {
	t.Parallel()
	app, clock, start := startAt(t)
	alice, home, issued := householdInvitation(t, app)

	// Bea redeems, then loses her Admission.
	createAccount(t, app, issued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
	bea := claimant(t, app)
	registerClaimed(t, app, bea).AssertStatus(t, http.StatusCreated)
	realm := app.DefaultRealm()
	revokeAdmission(t, app, realm, app.Founder(realm), userID(t, app, bea)).AssertStatus(t, http.StatusNoContent)

	// Carol claims one and joins with another.
	second := issueInvitation(t, app, alice, home.HouseholdID)
	createAccount(t, app, second.Code, "carol@example.com", "Carol").AssertStatus(t, http.StatusAccepted)
	app.Register(t, apitest.Issuer, lastIdentity(t, app))

	clock.set(start.Add(31 * day))
	sweepIdentities(t, app, nil, nil)

	if got := app.IdentityProvider.Users(); len(got) != 2 {
		t.Errorf("identities = %+v, want both kept", got)
	}

	assertDeletionsRecorded(t, app, 0)
}

func TestADeletionThatWasNotRecordedIsRecordedByTheNextSweep(t *testing.T) {
	t.Parallel()
	app, clock, start := startAt(t)
	_, _, issued := householdInvitation(t, app)

	createAccount(t, app, issued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
	bea := lastIdentity(t, app)
	clock.set(start.Add(7 * day))

	// The worker stops between the deletion and its record.
	ctx, cancel := context.WithCancel(t.Context())
	app.IdentityProvider.AfterDelete(cancel)

	if got, err := app.SweepUnusedIdentities(ctx); err == nil || len(got.Deleted) != 0 {
		t.Fatalf("sweep = %+v, %v, want the record to fail", got, err)
	}

	if got := app.IdentityProvider.Users(); len(got) != 0 {
		t.Fatalf("identities = %+v, want none", got)
	}

	assertDeletionsRecorded(t, app, 0)
	sweepIdentities(t, app, []string{bea}, nil)
	assertDeletionsRecorded(t, app, 1)
}

func TestOneFailureDoesNotStopTheSweep(t *testing.T) {
	t.Parallel()
	app, clock, start := startAt(t)
	alice, home, first := householdInvitation(t, app)
	second := issueInvitation(t, app, alice, home.HouseholdID)

	createAccount(t, app, first.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
	bea := lastIdentity(t, app)
	createAccount(t, app, second.Code, "carol@example.com", "Carol").AssertStatus(t, http.StatusAccepted)
	carol := lastIdentity(t, app)

	clock.set(start.Add(7 * day))
	app.IdentityProvider.FailDeleting(bea, errors.New("connection refused"))

	got, err := app.SweepUnusedIdentities(t.Context())
	if !slices.Equal(got.Deleted, []string{carol}) {
		t.Errorf("deleted %v, want Carol's %s", got.Deleted, carol)
	}

	if !errors.Is(err, householdsapp.ErrIdentityProviderUnavailable) || !strings.Contains(err.Error(), bea) ||
		strings.Contains(err.Error(), beaEmail) {
		t.Errorf("err = %v, want it to name Bea's identity and not the email", err)
	}

	app.IdentityProvider.FailDeleting(bea, nil)
	sweepIdentities(t, app, []string{bea}, nil)
}

// A claim from before the folds kept its time is found, and its time read
// from its event.
func TestAClaimFromBeforeTheSweepIsSwept(t *testing.T) {
	t.Parallel()
	app, clock, start := startAt(t)
	_, _, issued := householdInvitation(t, app)

	createAccount(t, app, issued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)

	conn, err := pgx.Connect(t.Context(), app.OwnerURL())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())

	tag, err := conn.Exec(t.Context(),
		`UPDATE household_invitations SET claimed_at = NULL, schema_version = 2 WHERE claimed_subject IS NOT NULL`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("age the fold: %v, %v", tag, err)
	}

	clock.set(start.Add(7*day - time.Second))
	sweepIdentities(t, app, nil, nil)
	clock.set(start.Add(7 * day))
	sweepIdentities(t, app, []string{lastIdentity(t, app)}, nil)
}

// neverJoined reads the gauge: its value, and whether it was reported.
func neverJoined(t *testing.T, app *apitest.App) (int64, bool) {
	t.Helper()

	var all metricdata.ResourceMetrics
	if err := app.Metrics.Collect(t.Context(), &all); err != nil {
		t.Fatal(err)
	}

	for _, scope := range all.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != wiring.NeverJoinedMetric {
				continue
			}

			points := m.Data.(metricdata.Gauge[int64]).DataPoints
			if len(points) != 1 || points[0].Attributes.Len() != 0 {
				t.Fatalf("points = %+v, want one with no labels", points)
			}

			return points[0].Value, true
		}
	}

	return 0, false
}

// awaitASuccessfulSweep waits for the time of one, which is the real time.
func awaitASuccessfulSweep(t *testing.T, app *apitest.App) {
	t.Helper()

	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var all metricdata.ResourceMetrics
		if err := app.Metrics.Collect(t.Context(), &all); err != nil {
			t.Fatal(err)
		}

		for _, scope := range all.ScopeMetrics {
			for _, m := range scope.Metrics {
				if m.Name != wiring.LastSweepMetric {
					continue
				}

				at := m.Data.(metricdata.Gauge[float64]).DataPoints[0].Value
				if age := float64(time.Now().Unix()) - at; age < 60 {
					return
				}
			}
		}
	}

	t.Fatal("no successful sweep was reported")
}

func awaitNeverJoined(t *testing.T, app *apitest.App, want int64) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)

	for {
		got, ok := neverJoined(t, app)
		if ok && got == want {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("gauge = %d (reported %t), want %d", got, ok, want)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func TestTheWorkerReportsIdentitiesThatNeverJoined(t *testing.T) {
	t.Parallel()
	app, clock, start := startAt(t, apitest.WithSweepInterval(20*time.Millisecond))
	_, _, issued := householdInvitation(t, app)

	createAccount(t, app, issued.Code, beaEmail, "Bea").AssertStatus(t, http.StatusAccepted)
	bea := lastIdentity(t, app)
	app.IdentityProvider.SetCredential(bea)
	awaitNeverJoined(t, app, 0)
	awaitASuccessfulSweep(t, app)

	clock.set(start.Add(30 * day))
	awaitNeverJoined(t, app, 1)

	// A provider that is down must not look like nobody is left.
	app.IdentityProvider.Fail(errors.New("connection refused"))

	failed := func() bool { return strings.Contains(fmt.Sprint(app.Logs.Records(t)), "connection refused") }
	for deadline := time.Now().Add(10 * time.Second); !failed(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the failed sweep was not logged")
		}
	}

	if got, _ := neverJoined(t, app); got != 1 {
		t.Errorf("gauge = %d while the provider is down, want 1 still", got)
	}

	app.IdentityProvider.Fail(nil)

	if err := app.IdentityProvider.DeleteUser(t.Context(), bea); err != nil {
		t.Fatal(err)
	}

	awaitNeverJoined(t, app, 0)

	logs := fmt.Sprint(app.Logs.Records(t))
	if !strings.Contains(logs, bea) || strings.Contains(logs, beaEmail) {
		t.Error("the logs must name the identity by its ID, and never the email")
	}
}

func TestWithoutProvisioningThereIsNoSweep(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t, apitest.WithoutAccountCreation(), apitest.WithSweepInterval(time.Hour))

	deadline := time.Now().Add(10 * time.Second)

	for {
		for _, r := range app.Logs.Records(t) {
			if r["msg"] != "worker started" {
				continue
			}

			if r["sweeps"] != float64(1) {
				t.Errorf("sweeps = %v, want only the missing payments", r["sweeps"])
			}

			return
		}

		if time.Now().After(deadline) {
			t.Fatal("the worker didn't start")
		}

		time.Sleep(10 * time.Millisecond)
	}
}
