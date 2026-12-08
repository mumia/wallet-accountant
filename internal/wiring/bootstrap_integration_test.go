//go:build integration

package wiring_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"

	"github.com/mumia/wallet-accountant/internal/apitest"
	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/wiring"
)

type me struct {
	UserID      string `json:"user_id"`
	DisplayName string `json:"display_name,omitempty"`
}

type realm struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	IsOperator bool   `json:"is_operator"`
}

func TestBootstrapCreatesARealmWhoseCodeMakesItsFirstOperator(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)

	created, err := app.RunBootstrap(t)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	if _, err := uuid.Parse(created.RealmID); err != nil || created.RealmID == apitest.RealmID {
		t.Fatalf("bootstrap printed realm %q, want a new Realm's ID", created.RealmID)
	}

	if n := len(created.Code); n < 43 {
		t.Errorf("code has %d characters, want at least 43 (256 bits)", n)
	}

	another, err := app.RunBootstrap(t)
	if err != nil {
		t.Fatalf("bootstrap again: %v", err)
	}

	if another.RealmID == created.RealmID || another.Code == created.Code {
		t.Errorf("a second bootstrap printed %+v, want another Realm with another code", another)
	}

	owner := app.TokenFor("https://issuer.example", "owner")

	// Nobody is admitted until the code is redeemed, naming the Realm.
	app.Get(t, "/api/realms/"+created.RealmID+"/households", owner).
		AssertProblem(t, http.StatusForbidden, "/problems/registration-required")
	app.Post(t, "/api/registrations", owner, map[string]string{"invitation_code": created.Code, "display_name": "Ana"}).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/realm-name-required")

	var redeemed struct {
		Realm     realm           `json:"realm"`
		Household json.RawMessage `json:"household"`
	}
	app.Post(t, "/api/registrations", owner,
		map[string]string{"invitation_code": created.Code, "display_name": "Ana", "realm_name": " The Silvas "}).
		AssertJSON(t, http.StatusCreated, &redeemed)

	if want := (realm{ID: created.RealmID, Name: "The Silvas", IsOperator: true}); redeemed.Realm != want ||
		redeemed.Household != nil {
		t.Errorf("registration answered %+v, want the named Realm, as its Operator, and no Household", redeemed)
	}

	var households struct {
		Items []json.RawMessage `json:"items"`
	}
	app.Get(t, "/api/realms/"+created.RealmID+"/households", owner).AssertJSON(t, http.StatusOK, &households)

	if len(households.Items) != 0 {
		t.Errorf("Households after redeeming the bootstrap code = %s, want none", households.Items)
	}

	var got me
	app.Get(t, "/api/me", owner).AssertJSON(t, http.StatusOK, &got)

	if got.UserID == "" || got.DisplayName != "Ana" {
		t.Errorf("GET /me = %+v, want a User named Ana", got)
	}

	// Admitted to the new Realm only.
	app.Get(t, "/api/realms/"+another.RealmID+"/households", owner).AssertProblem(t, http.StatusNotFound, "about:blank")

	// The Realm, its Admission and its Operator survive a rebuild.
	app.Rebuild(t)
	app.Get(t, "/api/realms/"+created.RealmID+"/households", owner).AssertJSON(t, http.StatusOK, &households)
	app.Post(t, "/api/redemptions", owner, map[string]string{"invitation_code": created.Code, "realm_name": "Again"}).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-invitation")

	silvas := apitest.Realm{ID: uuid.MustParse(created.RealmID), Path: "/api/realms/" + created.RealmID}
	app.Post(t, "/api/redemptions", owner, map[string]string{
		"invitation_code": app.SeedInvitationTo(t, silvas, time.Now().Add(time.Hour)),
	}).AssertJSON(t, http.StatusCreated, &redeemed)

	if want := (realm{ID: created.RealmID, Name: "The Silvas", IsOperator: true}); redeemed.Realm != want {
		t.Errorf("after a rebuild, the Realm is %+v, want %+v", redeemed.Realm, want)
	}

	assertNotLogged(t, app, created.Code, another.Code)
}

func TestBootstrapWithARealmReissuesItsCodeUntilItIsRedeemed(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)

	first, err := app.RunBootstrap(t)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	second, err := app.RunBootstrap(t, "--realm", first.RealmID)
	if err != nil {
		t.Fatalf("bootstrap --realm: %v", err)
	}

	if second.RealmID != first.RealmID || second.Code == first.Code {
		t.Fatalf("reissue printed %+v, want the same Realm with a new code", second)
	}

	owner := app.TokenFor("https://issuer.example", "owner")
	body := func(code string) map[string]string {
		return map[string]string{"invitation_code": code, "display_name": "Ana", "realm_name": "The Silvas"}
	}

	// The reissue replaced the earlier code.
	app.Post(t, "/api/registrations", owner, body(first.Code)).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-invitation")
	app.Post(t, "/api/registrations", owner, body(second.Code)).AssertStatus(t, http.StatusCreated)

	// Ticket 07 of .scratch/realms turns this refusal into a recovery code.
	if _, err := app.RunBootstrap(t, "--realm", first.RealmID); !errors.Is(err, householdsapp.ErrBootstrapRefused) {
		t.Errorf("bootstrap --realm after the code was redeemed: err = %v, want ErrBootstrapRefused", err)
	}

	assertNotLogged(t, app, first.Code, second.Code)
}

func TestBootstrapRefusesAnUnknownRealm(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)

	if _, err := app.RunBootstrap(t, "--realm", uuid.NewString()); !errors.Is(err, householdsapp.ErrUnknownRealm) {
		t.Errorf("bootstrap --realm with an unknown ID: err = %v, want ErrUnknownRealm", err)
	}

	for _, args := range [][]string{{"--realm", "not-a-uuid"}, {"--realm"}, {"extra"}, {"--other", "x"}} {
		if _, err := app.RunBootstrap(t, args...); !errors.Is(err, wiring.ErrInvalidRealmArgument) {
			t.Errorf("bootstrap %v: err = %v, want ErrInvalidRealmArgument", args, err)
		}
	}
}

func assertNotLogged(t *testing.T, app *apitest.App, secrets ...string) {
	t.Helper()

	records := app.Logs.Records(t)
	if len(records) == 0 {
		t.Fatal("no log records captured; the check would prove nothing")
	}

	otlp := app.OTLPLogs.Records()
	if len(otlp) == 0 {
		t.Fatal("no OpenTelemetry log records captured; the check would prove nothing")
	}

	var all strings.Builder

	for _, rec := range records {
		for k, v := range rec {
			all.WriteString(k + "=" + toString(v) + "\n")
		}
	}

	for _, rec := range otlp {
		all.WriteString(rec.Body().String() + "\n")
		rec.WalkAttributes(func(kv attribute.KeyValue) bool {
			all.WriteString(string(kv.Key) + "=" + kv.Value.String() + "\n")

			return true
		})
	}

	for _, s := range secrets {
		if strings.Contains(all.String(), s) {
			t.Errorf("an Invitation code appears in the logs")
		}
	}
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}

	if m, ok := v.(map[string]any); ok {
		var b strings.Builder
		for k, x := range m {
			b.WriteString(k + "=" + toString(x) + ";")
		}

		return b.String()
	}

	return ""
}
