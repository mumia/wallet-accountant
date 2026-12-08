package apitest

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/wiring"
)

// Realm is a Realm of the App, for a test that needs more than RealmID's.
type Realm struct {
	ID uuid.UUID
	// Path is the Realm's path, under which its Households are.
	Path string
}

// DefaultRealm is the Realm Start created, RealmID.
func (a *App) DefaultRealm() Realm {
	return Realm{ID: uuid.MustParse(RealmID), Path: RealmPath}
}

// NewRealm creates another Realm, as the bootstrap run mode does. Like
// RealmID's, it is founded before the first Invitation to it is seeded.
func (a *App) NewRealm(t testing.TB) Realm {
	t.Helper()

	created, err := a.realms.Create(t.Context())
	if err != nil {
		t.Fatalf("create realm: %v", err)
	}

	a.mu.Lock()
	a.bootstrapCodes[created.RealmID] = created.Code
	a.mu.Unlock()

	return Realm{ID: created.RealmID, Path: "/api/realms/" + created.RealmID.String()}
}

// BootstrapCode returns the Realm's bootstrap code, which nobody has
// redeemed yet, and forgets it: the test founds the Realm itself.
func (a *App) BootstrapCode(t testing.TB, realm Realm) string {
	t.Helper()

	a.mu.Lock()
	defer a.mu.Unlock()

	code, ok := a.bootstrapCodes[realm.ID]
	if !ok {
		t.Fatalf("realm %s was already founded", realm.ID)
	}

	delete(a.bootstrapCodes, realm.ID)

	return code
}

// found redeems the Realm's bootstrap code, unless that was done, as the
// Realm's founder: an identity of its own, which becomes its first Operator
// and names it "Realm".
func (a *App) found(t testing.TB, realm Realm) {
	t.Helper()

	a.mu.Lock()
	code, ok := a.bootstrapCodes[realm.ID]
	delete(a.bootstrapCodes, realm.ID)
	a.mu.Unlock()

	if !ok {
		return
	}

	founder := a.TokenFor("https://founder.example", realm.ID.String())
	res := a.Post(t, "/api/registrations", founder,
		map[string]string{"invitation_code": code, "display_name": "Founder", "realm_name": "Realm"})

	if res.Status != http.StatusCreated {
		t.Fatalf("found realm %s: status %d; body: %s", realm.ID, res.Status, res.Body)
	}
}

// SeedInvitation issues an Invitation to RealmID's Realm alone, valid for
// 24 hours, and returns its code. Tests use it to register several
// identities without an Operator of the Realm issuing each one.
func (a *App) SeedInvitation(t testing.TB) string {
	t.Helper()

	return a.SeedInvitationWith(t, time.Now().Add(domain.CodeLifetime))
}

// SeedInvitationWith issues an Invitation to RealmID's Realm that expires
// at expiresAt (which may be in the past), and returns its code.
func (a *App) SeedInvitationWith(t testing.TB, expiresAt time.Time) string {
	t.Helper()

	return a.SeedInvitationTo(t, a.DefaultRealm(), expiresAt)
}

// SeedInvitationTo issues an Invitation to the Realm alone that expires at
// expiresAt, once the Realm is founded, and returns its code.
func (a *App) SeedInvitationTo(t testing.TB, realm Realm, expiresAt time.Time) string {
	t.Helper()

	a.found(t, realm)

	code, err := a.users.IssueInvitation(t.Context(), realm.ID, expiresAt)
	if err != nil {
		t.Fatalf("seed invitation: %v", err)
	}

	return code
}

// Register makes the OIDC identity a User admitted to RealmID's Realm by
// redeeming a seeded Invitation, and returns a bearer token for it.
func (a *App) Register(t testing.TB, issuer, subject string) string {
	t.Helper()

	return a.RegisterIn(t, a.DefaultRealm(), issuer, subject)
}

// RegisterIn makes the OIDC identity a User admitted to the Realm by
// redeeming a seeded Invitation, and returns a bearer token for it.
func (a *App) RegisterIn(t testing.TB, realm Realm, issuer, subject string) string {
	t.Helper()

	code := a.SeedInvitationTo(t, realm, time.Now().Add(domain.CodeLifetime))
	token := a.TokenFor(issuer, subject)
	res := a.Post(t, "/api/registrations", token, map[string]string{"invitation_code": code, "display_name": "Ana"})

	if res.Status != http.StatusCreated {
		t.Fatalf("register %s %s: status %d; body: %s", issuer, subject, res.Status, res.Body)
	}

	return token
}

// RegisterWithoutDisplayName makes the OIDC identity a User as one registered
// before display names existed: its user.registered event has no
// displayname and its User has no name. It returns a bearer token for it.
func (a *App) RegisterWithoutDisplayName(t testing.TB, issuer, subject string) string {
	t.Helper()

	token := a.Register(t, issuer, subject)

	conn, err := pgx.Connect(t.Context(), a.ownerURL)
	if err != nil {
		t.Fatalf("connect as owner: %v", err)
	}
	defer conn.Close(context.WithoutCancel(t.Context()))

	// Only the owner may change an event.
	_, err = conn.Exec(t.Context(), `WITH u AS (
		    UPDATE users SET display_name = NULL
		    WHERE id = (SELECT user_id FROM user_identities WHERE oidc_issuer = $1 AND oidc_subject = $2)
		    RETURNING id)
		UPDATE event_store SET data = data - 'displayname'
		WHERE subject = (SELECT id FROM u) AND type = $3`,
		issuer, subject, householdsapp.UserRegisteredType)
	if err != nil {
		t.Fatalf("forget display name: %v", err)
	}

	return token
}

// RemoveFromEveryRealm deletes every Admission of the identity's User
// behind the app's back, as wa_owner, leaving the User: a stand-in for
// revoking them (ticket 06 of .scratch/realms), for tests of a User who is
// Unregistered again.
func (a *App) RemoveFromEveryRealm(t testing.TB, issuer, subject string) {
	t.Helper()

	conn, err := pgx.Connect(t.Context(), a.ownerURL)
	if err != nil {
		t.Fatalf("connect as owner: %v", err)
	}
	defer conn.Close(context.WithoutCancel(t.Context()))

	// The Admissions' streams go too: until revoking exists, granting
	// again starts them afresh.
	_, err = conn.Exec(t.Context(), `WITH u AS (
		    SELECT user_id FROM user_identities WHERE oidc_issuer = $1 AND oidc_subject = $2),
		  a AS (DELETE FROM admissions WHERE user_id = (SELECT user_id FROM u) RETURNING id)
		DELETE FROM event_store WHERE subject IN (SELECT id FROM a)`, issuer, subject)
	if err != nil {
		t.Fatalf("remove from every realm: %v", err)
	}
}

// Bootstrap is what the bootstrap run mode printed: the Realm and its code,
// and whether that is a recovery code rather than a bootstrap one.
type Bootstrap struct {
	RealmID  string
	Code     string
	Recovery bool
}

// RunBootstrap runs the bootstrap run mode with args against the app's
// database, with the app's telemetry, and returns the Realm and the code it
// printed.
func (a *App) RunBootstrap(t testing.TB, args ...string) (Bootstrap, error) {
	t.Helper()

	var out bytes.Buffer

	err := wiring.Run(t.Context(), wiring.ModeBootstrap, a.cfg, a.tel, wiring.Options{Stdout: &out, Args: args})
	if err != nil {
		return Bootstrap{}, err //nolint:wrapcheck // the run mode's own error
	}

	var printed Bootstrap

	// The Realm is the line "realm: <id>"; the code the only indented one.
	for line := range strings.Lines(out.String()) {
		if id, ok := strings.CutPrefix(line, "realm: "); ok {
			printed.RealmID = strings.TrimSpace(id)
		}

		if strings.HasPrefix(line, "    ") {
			printed.Code = strings.TrimSpace(line)
		}
	}

	if printed.RealmID == "" || printed.Code == "" {
		t.Fatalf("bootstrap printed no Realm or no code: %q", out.String())
	}

	printed.Recovery = strings.Contains(out.String(), "Recovery Invitation code")

	return printed, nil
}

// RunRealms runs the realms run mode with args against the app's database
// and returns what it printed.
func (a *App) RunRealms(t testing.TB, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	err := wiring.Run(t.Context(), wiring.ModeRealms, a.cfg, a.tel, wiring.Options{Stdout: &out, Args: args})

	return out.String(), err
}

// Rebuild runs the rebuild run mode against the app's database.
func (a *App) Rebuild(t testing.TB) {
	t.Helper()

	if err := wiring.Run(t.Context(), wiring.ModeRebuild, a.cfg, a.tel, wiring.Options{}); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
}

// Post sends body as JSON in a POST request.
func (a *App) Post(t testing.TB, path, token string, body any) *Response {
	t.Helper()

	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	return a.Do(t, http.MethodPost, path, token, bytes.NewReader(raw))
}

// PostWithKey sends body as JSON in a POST request with the Idempotency-Key
// header set to key.
func (a *App) PostWithKey(t testing.TB, path, token, key string, body any) *Response {
	t.Helper()

	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	return a.DoWithHeader(t, http.MethodPost, path, token, http.Header{"Idempotency-Key": {key}}, bytes.NewReader(raw))
}

// AssertJSON checks that the response is application/json with the given
// status, and decodes its body into v.
func (r *Response) AssertJSON(t testing.TB, status int, v any) {
	t.Helper()

	if r.Status != status {
		t.Fatalf("status = %d, want %d; body: %s", r.Status, status, r.Body)
	}

	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json; body: %s", ct, r.Body)
	}

	if err := json.Unmarshal(r.Body, v); err != nil {
		t.Fatalf("decode body: %v; body: %s", err, r.Body)
	}
}
