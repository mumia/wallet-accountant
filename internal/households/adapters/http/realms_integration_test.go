//go:build integration

package http_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

type realmList struct {
	Items []realm `json:"items"`
}

// foundRealm creates a Realm and founds it as the identity, which redeems
// its bootstrap code with the name and so becomes its first Operator. The
// identity may already be a User of another Realm.
func foundRealm(t *testing.T, app *apitest.App, token, name string) apitest.Realm {
	t.Helper()

	created := app.NewRealm(t)
	app.Post(t, "/api/redemptions", token,
		map[string]string{"invitation_code": app.BootstrapCode(t, created), "realm_name": name}).
		AssertJSON(t, http.StatusCreated, &redemption{})

	return created
}

func TestListingTheRealmsTheCallerIsAdmittedTo(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")
	app.NewRealm(t) // never founded: unnamed, and nobody is admitted to it
	foundRealm(t, app, app.Register(t, "https://issuer.example", "bea"), "The Silvas")

	var got realmList
	app.Get(t, "/api/realms", ana).AssertJSON(t, http.StatusOK, &got)

	want := []realm{
		{ID: apitest.RealmID, Name: "Realm"},
		{ID: costas.ID.String(), Name: "The Costas", IsOperator: true},
	}
	if len(got.Items) != len(want) || got.Items[0] != want[0] || got.Items[1] != want[1] {
		t.Errorf("realms = %+v, want %+v, in the order Ana was admitted", got.Items, want)
	}
}

func TestAnUnregisteredCallerHasNoRealmsToList(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)

	app.Get(t, "/api/realms", app.TokenFor("https://issuer.example", "nobody")).
		AssertProblem(t, http.StatusForbidden, "/problems/registration-required")
}

func TestReadingARealmTheCallerIsAdmittedTo(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")

	var got realm
	app.Get(t, apitest.RealmPath, ana).AssertJSON(t, http.StatusOK, &got)

	if want := (realm{ID: apitest.RealmID, Name: "Realm"}); got != want {
		t.Errorf("realm = %+v, want %+v", got, want)
	}

	app.Get(t, costas.Path, ana).AssertJSON(t, http.StatusOK, &got)

	if want := (realm{ID: costas.ID.String(), Name: "The Costas", IsOperator: true}); got != want {
		t.Errorf("realm = %+v, want %+v", got, want)
	}
}

// A Realm the caller isn't admitted to looks exactly like one that doesn't
// exist (ADR-0030).
func TestARealmTheCallerIsNotAdmittedToIsNotFound(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	silvas := foundRealm(t, app, app.Register(t, "https://issuer.example", "bea"), "The Silvas")

	for name, send := range map[string]func() *apitest.Response{
		"another realm": func() *apitest.Response { return app.Get(t, silvas.Path, ana) },
		"unknown realm": func() *apitest.Response { return app.Get(t, "/api/realms/"+uuid.NewString(), ana) },
		"unregistered caller": func() *apitest.Response {
			return app.Get(t, apitest.RealmPath, app.TokenFor("https://issuer.example", "nobody"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			send().AssertProblem(t, http.StatusNotFound, "about:blank")
		})
	}
}

func TestAnOperatorRenamesTheRealmWithATrimmedName(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")

	var renamed realm
	app.Patch(t, costas.Path, ana, map[string]string{"name": "  Casa Costa \t"}).AssertJSON(t, http.StatusOK, &renamed)

	want := realm{ID: costas.ID.String(), Name: "Casa Costa", IsOperator: true}
	if renamed != want {
		t.Errorf("renamed = %+v, want %+v", renamed, want)
	}

	var listed realmList
	if app.Get(t, "/api/realms", ana).AssertJSON(t, http.StatusOK, &listed); len(listed.Items) != 2 ||
		listed.Items[1] != want {
		t.Errorf("realms = %+v, want the renamed Realm second", listed.Items)
	}

	if data := app.EventData(t, "io.walletaccountant.households.realm.renamed.v1"); len(data) != 1 ||
		data[0] != `{"name": "Casa Costa"}` {
		t.Errorf("realm.renamed data = %v, want the trimmed name", data)
	}

	var me struct {
		UserID string `json:"user_id"`
	}

	app.Get(t, "/api/me", ana).AssertJSON(t, http.StatusOK, &me)

	if actors := app.EventActors(t, "io.walletaccountant.households.realm.renamed.v1"); len(actors) != 1 ||
		actors[0] != me.UserID {
		t.Errorf("realm.renamed actors = %v, want the Operator %s", actors, me.UserID)
	}
}

func TestRenamingARealmToItsNameRecordsNothing(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")

	app.Patch(t, costas.Path, ana, map[string]string{"name": " The Costas "}).AssertJSON(t, http.StatusOK, &realm{})

	if data := app.EventData(t, "io.walletaccountant.households.realm.renamed.v1"); len(data) != 0 {
		t.Errorf("realm.renamed data = %v, want none", data)
	}
}

func TestRenamingARealmRefusesABlankName(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	costas := foundRealm(t, app, ana, "The Costas")

	app.Patch(t, costas.Path, ana, map[string]string{"name": " \t "}).
		AssertProblem(t, http.StatusUnprocessableEntity, "/problems/invalid-realm")
}

func TestOnlyAnOperatorRenamesTheRealm(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")

	app.Patch(t, apitest.RealmPath, ana, map[string]string{"name": "Ana's Realm"}).
		AssertProblem(t, http.StatusForbidden, "/problems/operator-required")

	var got realm
	if app.Get(t, apitest.RealmPath, ana).AssertJSON(t, http.StatusOK, &got); got.Name != "Realm" {
		t.Errorf("name = %q, want it unchanged", got.Name)
	}
}

// An Operator of one Realm can't rename another: it answers 404, not 403,
// as a Realm that doesn't exist does (ADR-0030).
func TestAnOperatorCantRenameAnotherRealm(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)
	ana := app.Register(t, "https://issuer.example", "ana")
	foundRealm(t, app, ana, "The Costas")
	silvas := foundRealm(t, app, app.Register(t, "https://issuer.example", "bea"), "The Silvas")

	for name, path := range map[string]string{
		"another realm": silvas.Path,
		"unknown realm": "/api/realms/" + uuid.NewString(),
	} {
		t.Run(name, func(t *testing.T) {
			app.Patch(t, path, ana, map[string]string{"name": "Ours now"}).
				AssertProblem(t, http.StatusNotFound, "about:blank")
		})
	}
}
