//go:build integration

package wiring_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// A Realm the caller isn't admitted to, and a Household of another Realm,
// look exactly like ones that don't exist: every operation under
// /realms/{realm_id} answers 404 (ADR-0030, spec "Testing Decisions"). The
// operations come from the Bruno collection, which is generated from the
// contract, so a new operation is covered without touching this test.
func TestEveryOperationUnderAnotherRealmIsNotFound(t *testing.T) {
	t.Parallel()
	app := apitest.Start(t)

	// Alice uses the first Realm, Carol the second, and Bob both, with his
	// Household in the second.
	silvas, costas := app.DefaultRealm(), app.NewRealm(t)
	alice := app.Register(t, "https://issuer.example", "alice")
	carol := app.RegisterIn(t, costas, "https://issuer.example", "carol")
	bob := app.RegisterIn(t, costas, "https://issuer.example", "bob")
	app.Post(t, "/api/redemptions", bob, map[string]string{"invitation_code": app.SeedInvitation(t)}).
		AssertStatus(t, http.StatusCreated)

	alicesHome := createHousehold(t, app, silvas, alice)
	bobsHome := createHousehold(t, app, costas, bob)

	requests := realmRequests(t)
	if len(requests) < 80 {
		t.Fatalf("found %d operations under a Realm in the Bruno collection, want them all", len(requests))
	}

	for _, req := range requests {
		cases := []struct {
			who, token, realm, household string
		}{
			{"a caller not admitted to the Realm", carol, silvas.ID.String(), alicesHome},
			{"a Realm that doesn't exist", alice, uuid.NewString(), alicesHome},
		}

		if req.householdScoped() {
			cases = append(cases, struct{ who, token, realm, household string }{
				"a member of the Household, in another Realm it doesn't belong to", bob, silvas.ID.String(), bobsHome,
			})
		}

		for _, c := range cases {
			res := req.send(t, app, c.token, c.realm, c.household)

			want := http.StatusNotFound
			if pendingOperations[req.operation] {
				want = http.StatusNotImplemented
			}

			if res.Status != want {
				t.Errorf("%s %s (%s) for %s: status %d, want %d; body: %s",
					req.Method, req.URL, req.operation, c.who, res.Status, want, res.Body)
			}
		}
	}
}

// pendingOperations answer 501 until their ticket of .scratch/realms lands;
// each ticket removes its own.
var pendingOperations = map[string]bool{
	"getRealm": true, "changeRealm": true, "listAdmissions": true, "revokeAdmission": true,
	"promoteOperator": true, "demoteOperator": true, "listRealmNotifications": true,
	"markRealmNotificationRead": true, "createRealmInvitation": true, "listRealmInvitations": true,
	"revokeRealmInvitation": true,
}

func createHousehold(t *testing.T, app *apitest.App, realm apitest.Realm, token string) string {
	t.Helper()

	var created struct {
		HouseholdID string `json:"household_id"`
	}
	app.Post(t, realm.Path+"/households", token, map[string]string{"name": "Home", "base_currency": "EUR"}).
		AssertJSON(t, http.StatusCreated, &created)

	return created.HouseholdID
}

// brunoRequest is a request of the Bruno collection (api/bruno).
type brunoRequest struct {
	HTTP struct {
		Method string `yaml:"method"`
		URL    string `yaml:"url"`
		Params []struct {
			Name     string `yaml:"name"`
			Value    string `yaml:"value"`
			Type     string `yaml:"type"`
			Disabled bool   `yaml:"disabled"`
		} `yaml:"params"`
		Body struct {
			Type string    `yaml:"type"`
			Data yaml.Node `yaml:"data"`
		} `yaml:"body"`
	} `yaml:"http"`
	Docs string `yaml:"docs"`

	Method, URL, operation string
}

var operationName = regexp.MustCompile("Operation `([A-Za-z]+)`")

func realmRequests(t *testing.T) []brunoRequest {
	t.Helper()

	var requests []brunoRequest

	err := filepath.WalkDir("../../api/bruno", func(path string, _ os.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".yml") {
			return err
		}

		raw, err := os.ReadFile(path) //nolint:gosec // G304: the repository's own collection
		if err != nil {
			return err
		}

		var info struct {
			Info struct {
				Type string `yaml:"type"`
			} `yaml:"info"`
		}
		if err := yaml.Unmarshal(raw, &info); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}

		if info.Info.Type != "http" {
			return nil // a folder or the collection, not a request
		}

		var r brunoRequest
		if err := yaml.Unmarshal(raw, &r); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}

		r.URL = strings.TrimPrefix(r.HTTP.URL, "{{baseUrl}}")
		if !strings.HasPrefix(r.URL, "/realms/:realm_id") {
			return nil
		}

		r.Method = strings.ToUpper(r.HTTP.Method)
		if m := operationName.FindStringSubmatch(r.Docs); m != nil {
			r.operation = m[1]
		}

		requests = append(requests, r)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	slices.SortFunc(requests, func(a, b brunoRequest) int { return strings.Compare(a.URL+a.Method, b.URL+b.Method) })

	return requests
}

func (r brunoRequest) householdScoped() bool { return strings.Contains(r.URL, ":household_id") }

// pathValues are values for the path parameters that aren't IDs.
var pathValues = map[string]string{"month": "2026-01", "booking_month": "2026-01", "year": "2026", "date": "2026-01-15"}

// send sends the request as token, with the Realm and Household given, a
// new ID for every other ID in its path, and its example body.
func (r brunoRequest) send(t *testing.T, app *apitest.App, token, realm, household string) *apitest.Response {
	t.Helper()

	path := "/api" + r.URL
	query := url.Values{}

	for _, p := range r.HTTP.Params {
		switch {
		case p.Type == "query" && !p.Disabled && !strings.HasPrefix(p.Value, "{{"):
			query.Set(p.Name, p.Value)
		case p.Type != "path":
		case p.Name == "realm_id":
			path = strings.Replace(path, ":realm_id", realm, 1)
		case p.Name == "household_id":
			path = strings.Replace(path, ":household_id", household, 1)
		case pathValues[p.Name] != "":
			path = strings.Replace(path, ":"+p.Name, pathValues[p.Name], 1)
		default:
			path = strings.Replace(path, ":"+p.Name, uuid.NewString(), 1)
		}
	}

	if len(query) > 0 {
		path += "?" + query.Encode()
	}

	header := http.Header{}

	var body io.Reader

	switch r.HTTP.Body.Type {
	case "json":
		header.Set("Content-Type", "application/json")
		body = strings.NewReader(r.exampleBody(t))
	case "multipart-form":
		var parts []struct {
			Name     string `yaml:"name"`
			Type     string `yaml:"type"`
			Value    any    `yaml:"value"`
			Disabled bool   `yaml:"disabled"`
		}
		if err := r.HTTP.Body.Data.Decode(&parts); err != nil {
			t.Fatal(err)
		}

		var buf bytes.Buffer

		form := multipart.NewWriter(&buf)

		for _, p := range parts {
			switch {
			case p.Disabled:
			case p.Type == "file":
				w, _ := form.CreateFormFile(p.Name, "statement.csv")
				_, _ = w.Write([]byte("date,description,amount\n2026-01-02,Rent,-700.00\n"))
			default:
				value, _ := p.Value.(string)
				_ = form.WriteField(p.Name, value)
			}
		}

		_ = form.Close()

		header.Set("Content-Type", form.FormDataContentType())
		body = &buf
	}

	return app.DoWithHeader(t, r.Method, path, token, header, body)
}

// exclusiveFields are fields an example body sends beside others they
// exclude, which the operation refuses before it looks at the Realm.
var exclusiveFields = map[string][]string{
	"recordCashTransaction":     {"counterpart_account_id"},
	"acceptImportedTransaction": {"transfer_account_id", "match_transaction_id", "match_imported_transaction_id"},
	"createRule":                {"expected_count"},
}

// exampleBody is the request's example JSON body without its exclusive
// fields.
func (r brunoRequest) exampleBody(t *testing.T) string {
	t.Helper()

	drop := exclusiveFields[r.operation]
	if len(drop) == 0 {
		return r.HTTP.Body.Data.Value
	}

	var body map[string]any
	if err := json.Unmarshal([]byte(r.HTTP.Body.Data.Value), &body); err != nil {
		t.Fatalf("%s: example body: %v", r.operation, err)
	}

	for _, field := range drop {
		delete(body, field)
	}

	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	return string(raw)
}
