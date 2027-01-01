package idp_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/mumia/wallet-accountant/internal/households/adapters/idp"
	"github.com/mumia/wallet-accountant/internal/households/app"
)

const (
	userID = "01a2d2f5-49dc-71ec-97d1-db26a97a7525"
	email  = "ana@example.com"
	name   = "Ana Silva Costa"
	org    = "users-org"
	token  = "secret-token"
)

// answer is a canned answer. The errors are Zitadel v4.20.5's own, as
// recorded against the local cluster, with the email added to their message:
// nothing says Zitadel never quotes it.
type answer struct {
	status int
	body   string
}

func failure(status int, id string) answer {
	return answer{status, `{"code":9,"message":"` + email + ` ` + name + ` (` + id + `)","details":[` +
		`{"@type":"type.googleapis.com/zitadel.v1.ErrorDetail","id":"` + id + `","message":"` + email + `"}]}`}
}

var (
	created      = answer{http.StatusOK, `{"userId":"` + userID + `","emailCode":"ABC123"}`}
	idExists     = failure(http.StatusBadRequest, "COMMAND-7yiox1isql")
	nameTaken    = failure(http.StatusConflict, "V3-DKcYh")
	notFound     = failure(http.StatusNotFound, "QUERY-Dfbg2")
	noMembership = failure(http.StatusNotFound, "AUTHZ-cdgFk")
	inUsersOrg   = answer{http.StatusOK, `{"details":{"resourceOwner":"` + org + `"},"user":{"userId":"` + userID + `"}}`}
	inOtherOrg   = answer{http.StatusOK, `{"details":{"resourceOwner":"platform"},"user":{"userId":"` + userID + `"}}`}
)

const (
	search  = "POST /v2/users"
	create  = "POST /v2/users/human"
	get     = "GET /v2/users/" + userID
	methods = "GET /v2/users/" + userID + "/authentication_methods"
	invite  = "POST /v2/users/" + userID + "/invite_code"
	remove  = "DELETE /v2/users/" + userID
)

// zitadel is a server that gives each operation its canned answer and keeps
// the bodies it was sent.
type zitadel struct {
	*idp.Zitadel
	mu     sync.Mutex
	bodies map[string]map[string]any
}

func newZitadel(t *testing.T, answers map[string]answer) *zitadel {
	t.Helper()

	z := &zitadel{bodies: map[string]map[string]any{}}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		op := r.Method + " " + r.URL.Path

		if got := r.Header.Get("Authorization"); got != "Bearer "+token {
			t.Errorf("%s: Authorization = %q", op, got)
		}

		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}

		if len(raw) > 0 {
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("%s: body %q: %v", op, raw, err)
			}

			z.mu.Lock()
			z.bodies[op] = body
			z.mu.Unlock()
		}

		a, ok := answers[op]
		if !ok {
			t.Errorf("unexpected call %s", op)
		}

		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
	}))
	t.Cleanup(srv.Close)

	z.Zitadel = idp.NewZitadel(srv.URL+"/", token, org)

	return z
}

// body returns what was sent to the operation, as JSON with sorted keys.
func (z *zitadel) body(t *testing.T, op string) string {
	t.Helper()
	z.mu.Lock()
	defer z.mu.Unlock()

	raw, err := json.Marshal(z.bodies[op])
	if err != nil {
		t.Fatal(err)
	}

	return string(raw)
}

func TestZitadelCreatesTheUserInTheUsersOrgWithoutAnEmailOfItsOwn(t *testing.T) {
	t.Parallel()

	z := newZitadel(t, map[string]answer{create: created})
	if err := z.CreateUser(t.Context(), userID, email, name); err != nil {
		t.Fatal(err)
	}

	want := `{"email":{"email":"ana@example.com","returnCode":{}},"organization":{"orgId":"users-org"},` +
		`"profile":{"displayName":"Ana Silva Costa","familyName":"Silva Costa","givenName":"Ana"},` +
		`"userId":"` + userID + `","username":"ana@example.com"}`
	if got := z.body(t, create); got != want {
		t.Errorf("sent %s\nwant %s", got, want)
	}
}

func TestZitadelGivesAOneWordNameTheFamilyNameItRequires(t *testing.T) {
	t.Parallel()

	z := newZitadel(t, map[string]answer{create: created})
	if err := z.CreateUser(t.Context(), userID, email, "Ana"); err != nil {
		t.Fatal(err)
	}

	if got := z.body(t, create); !strings.Contains(got, `"familyName":"Ana","givenName":"Ana"`) {
		t.Errorf("sent %s", got)
	}
}

func TestZitadelCreateUserConflicts(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		create    answer
		get       answer
		wantOK    bool
		wantTaken bool
	}{
		{name: "the user exists already", create: idExists, get: inUsersOrg, wantOK: true},
		{name: "another process just created the user", create: nameTaken, get: inUsersOrg, wantOK: true},
		{name: "the login name is another user's", create: nameTaken, get: notFound, wantTaken: true},
		{name: "the user exists in another org", create: idExists, get: inOtherOrg},
		{name: "the user exists, then is not found", create: idExists, get: notFound},
		// Releasing the claim on either of these could take it from someone
		// who has an account.
		{name: "the token may not read the user", create: nameTaken, get: noMembership},
		{name: "looking for the user fails", create: nameTaken, get: answer{http.StatusBadGateway, "bad gateway"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := newZitadel(t, map[string]answer{create: tc.create, get: tc.get}).CreateUser(t.Context(), userID, email, name)
			if (err == nil) != tc.wantOK || errors.Is(err, app.ErrLoginNameTaken) != tc.wantTaken {
				t.Errorf("err = %v, want ok %t, login name taken %t", err, tc.wantOK, tc.wantTaken)
			}
		})
	}
}

func TestZitadelLooksForTheLoginName(t *testing.T) {
	t.Parallel()

	for body, want := range map[string]bool{
		`{"details":{"timestamp":"2027-01-01T20:33:24Z"}}`:                                 false,
		`{"details":{"totalResult":"1"},"result":[{"userId":"1","username":"ana@x.com"}]}`: true,
	} {
		z := newZitadel(t, map[string]answer{search: {http.StatusOK, body}})

		got, err := z.LoginNameExists(t.Context(), email)
		if err != nil || got != want {
			t.Errorf("LoginNameExists with %s = %t, %v, want %t", body, got, err, want)
		}

		sent := `{"queries":[{"loginNameQuery":{"loginName":"ana@example.com","method":"TEXT_QUERY_METHOD_EQUALS_IGNORE_CASE"}}]}`
		if got := z.body(t, search); got != sent {
			t.Errorf("sent %s\nwant %s", got, sent)
		}
	}
}

func TestZitadelHasAuthMethod(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		answer     answer
		want       bool
		wantExists bool
		wantErr    bool
	}{
		{name: "none", answer: answer{http.StatusOK, `{"details":{}}`}, wantExists: true},
		{
			name: "password", answer: answer{http.StatusOK, `{"authMethodTypes":["AUTHENTICATION_METHOD_TYPE_PASSWORD"]}`},
			want: true, wantExists: true,
		},
		{name: "no such user", answer: notFound},
		{name: "a token without rights", answer: noMembership, wantErr: true},
		{name: "not JSON", answer: answer{http.StatusOK, "<html>" + email}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, exists, err := newZitadel(t, map[string]answer{methods: tc.answer}).HasAuthMethod(t.Context(), userID)
			if got != tc.want || exists != tc.wantExists || (err != nil) != tc.wantErr {
				t.Errorf("HasAuthMethod = %t, %t, %v, want %t, %t, error %t", got, exists, err,
					tc.want, tc.wantExists, tc.wantErr)
			}
		})
	}
}

// A 404 alone doesn't say the user is gone: a token without rights gets one
// too, and so does everyone while the Gateway has no Zitadel behind it.
func TestZitadelDeletesAUser(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		answer  answer
		wantErr bool
	}{
		{name: "deleted", answer: answer{http.StatusOK, `{"details":{}}`}},
		{name: "already gone", answer: failure(http.StatusNotFound, "COMMAND-bd4ir1mblj")},
		{name: "a token without rights", answer: noMembership, wantErr: true},
		{name: "no Zitadel", answer: answer{http.StatusNotFound, "404 page not found"}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := newZitadel(t, map[string]answer{remove: tc.answer}).DeleteUser(t.Context(), userID)
			if (err != nil) != tc.wantErr {
				t.Errorf("DeleteUser = %v, want error %t", err, tc.wantErr)
			}
		})
	}
}

func TestZitadelEmailsTheSetupLinkAndNeverAsksForIt(t *testing.T) {
	t.Parallel()

	z := newZitadel(t, map[string]answer{invite: {http.StatusOK, `{}`}})
	if err := z.SendSetupEmail(t.Context(), userID); err != nil {
		t.Fatal(err)
	}

	if got := z.body(t, invite); got != `{"sendCode":{"applicationName":"Wallet Accountant"}}` {
		t.Errorf("sent %s", got)
	}
}

// The errors are logged, so they say what failed and nothing about whom.
func TestZitadelErrorsHoldNothingPersonalOrSecret(t *testing.T) {
	t.Parallel()

	refused := failure(http.StatusForbidden, "AUTH-Bs7Ds")
	odd := failure(http.StatusInternalServerError, email)
	redirect := answer{http.StatusFound, ""}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()

	for name, z := range map[string]app.IdentityProvisioner{
		"refused": newZitadel(t, map[string]answer{search: refused, create: refused, methods: refused, invite: refused, remove: refused}),
		"odd ID":  newZitadel(t, map[string]answer{search: odd, create: odd, methods: odd, invite: odd, remove: odd}),
		"redirect": newZitadel(t, map[string]answer{
			search: redirect, create: redirect, methods: redirect, invite: redirect, remove: redirect,
		}),
		"unreachable": idp.NewZitadel(gone.URL, token, org),
	} {
		_, searchErr := z.LoginNameExists(t.Context(), email)
		_, _, methodsErr := z.HasAuthMethod(t.Context(), userID)

		for op, err := range map[string]error{
			"LoginNameExists": searchErr, "HasAuthMethod": methodsErr,
			"CreateUser":     z.CreateUser(t.Context(), userID, email, "Ana Silva Costa"),
			"SendSetupEmail": z.SendSetupEmail(t.Context(), userID),
			"DeleteUser":     z.DeleteUser(t.Context(), userID),
		} {
			if err == nil {
				t.Errorf("%s: %s succeeded", name, op)

				continue
			}

			for _, secret := range []string{email, "Silva", token, userID} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("%s: %s: error %q holds %q", name, op, err, secret)
				}
			}
		}
	}
}
