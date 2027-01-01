package idp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/mumia/wallet-accountant/internal/households/app"
)

const (
	// zitadelTimeout bounds each call: the request that needs it waits.
	zitadelTimeout = 5 * time.Second
	// zitadelMaxResponse is the most of a response that is read.
	zitadelMaxResponse = 1 << 20
	// applicationName is what the setup email invites the person to.
	applicationName = "Wallet Accountant"
)

// The IDs of Zitadel's errors that mean something to the port (v4.20.5).
// The HTTP status alone doesn't: a token without rights gets a 404 too.
const (
	zitadelUserIDExists   = "COMMAND-7yiox1isql"
	zitadelLoginNameTaken = "V3-DKcYh"
	zitadelUserNotFound   = "QUERY-Dfbg2"
	// zitadelNoUserToDelete is what deleting answers instead of
	// zitadelUserNotFound.
	zitadelNoUserToDelete = "COMMAND-bd4ir1mblj"
)

// errOtherOrg is returned when a user with the ID the app chose is in an
// organisation other than the users org.
var errOtherOrg = errors.New("zitadel: the user is not in the users org")

// zitadelErrorID is what an error ID looks like. Anything else in its place
// is left out of errors, which are logged.
var zitadelErrorID = regexp.MustCompile(`^[A-Za-z0-9]{1,20}-[A-Za-z0-9]{1,20}$`)

// Zitadel creates identities in one organisation of a Zitadel instance, the
// users org, through its v2 API (ADR-0031). Its token belongs to a machine
// user that is ORG_USER_MANAGER of that organisation and nothing else.
type Zitadel struct {
	client *http.Client
	apiURL string
	token  string
	orgID  string
}

var _ app.IdentityProvisioner = (*Zitadel)(nil)

// NewZitadel returns the provisioner for the users org orgID. apiURL must be
// Zitadel's public address: Zitadel builds the link it emails from the
// address it is called at.
func NewZitadel(apiURL, token, orgID string) *Zitadel {
	return &Zitadel{
		client: &http.Client{
			Timeout: zitadelTimeout,
			// The API never redirects; following one could take the token
			// and the person's email elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		apiURL: strings.TrimRight(apiURL, "/"), token: token, orgID: orgID,
	}
}

// Available implements app.IdentityProvisioner.
func (*Zitadel) Available() bool { return true }

// LoginNameExists implements app.IdentityProvisioner. The token sees only
// the users org, so a login name of another organisation goes unnoticed here
// and CreateUser reports it.
func (z *Zitadel) LoginNameExists(ctx context.Context, email string) (bool, error) {
	var found struct {
		Result []struct{} `json:"result"`
	}

	err := z.call(ctx, "search login name", http.MethodPost, "/v2/users", map[string]any{
		"queries": []any{map[string]any{"loginNameQuery": map[string]any{
			"loginName": email, "method": "TEXT_QUERY_METHOD_EQUALS_IGNORE_CASE",
		}}},
	}, &found)

	return len(found.Result) > 0, err
}

// CreateUser implements app.IdentityProvisioner.
func (z *Zitadel) CreateUser(ctx context.Context, id, email, displayName string) error {
	given, family := splitName(displayName)

	err := z.call(ctx, "create user", http.MethodPost, "/v2/users/human", map[string]any{
		"userId":       id,
		"organization": map[string]any{"orgId": z.orgID},
		"username":     email,
		"profile":      map[string]any{"givenName": given, "familyName": family, "displayName": displayName},
		// The code comes back, and is dropped, so that Zitadel sends no
		// verification email of its own: the setup link verifies the email.
		"email": map[string]any{"email": email, "returnCode": map[string]any{}},
	}, nil)

	// Two processes may create the same user at once, and the loser can be
	// told of its own login name, so both conflicts ask whether the user is
	// there.
	taken := isZitadelError(err, zitadelLoginNameTaken)
	if !taken && !isZitadelError(err, zitadelUserIDExists) {
		return err
	}

	exists, getErr := z.userExists(ctx, id)

	switch {
	case getErr != nil:
		return getErr
	case exists:
		return nil
	case taken:
		return app.ErrLoginNameTaken
	default:
		return err
	}
}

// HasAuthMethod implements app.IdentityProvisioner.
func (z *Zitadel) HasAuthMethod(ctx context.Context, id string) (has, exists bool, err error) {
	var methods struct {
		Types []string `json:"authMethodTypes"`
	}

	err = z.call(ctx, "list authentication methods", http.MethodGet,
		"/v2/users/"+url.PathEscape(id)+"/authentication_methods", nil, &methods)
	if isZitadelError(err, zitadelUserNotFound) {
		return false, false, nil
	}

	return len(methods.Types) > 0, err == nil, err
}

// DeleteUser implements app.IdentityProvisioner.
func (z *Zitadel) DeleteUser(ctx context.Context, id string) error {
	err := z.call(ctx, "delete user", http.MethodDelete, "/v2/users/"+url.PathEscape(id), nil, nil)
	if isZitadelError(err, zitadelNoUserToDelete) {
		return nil
	}

	return err
}

// SendSetupEmail implements app.IdentityProvisioner. It never asks for the
// code to be returned: Zitadel would then mark an address as verified that
// nobody proved is theirs.
func (z *Zitadel) SendSetupEmail(ctx context.Context, id string) error {
	return z.call(ctx, "send setup email", http.MethodPost, "/v2/users/"+url.PathEscape(id)+"/invite_code",
		map[string]any{"sendCode": map[string]any{"applicationName": applicationName}}, nil)
}

// userExists reports whether the user exists in the users org. One that is
// anywhere else is an error.
func (z *Zitadel) userExists(ctx context.Context, id string) (bool, error) {
	var user struct {
		Details struct {
			ResourceOwner string `json:"resourceOwner"`
		} `json:"details"`
	}

	err := z.call(ctx, "get user", http.MethodGet, "/v2/users/"+url.PathEscape(id), nil, &user)

	switch {
	case isZitadelError(err, zitadelUserNotFound):
		return false, nil
	case err != nil:
		return false, err
	case user.Details.ResourceOwner != z.orgID:
		return false, errOtherOrg
	}

	return true, nil
}

// zitadelError is an answer other than 2xx. Zitadel's message is left out,
// because it may quote the request.
type zitadelError struct {
	operation string
	status    int
	id        string
}

func (e *zitadelError) Error() string {
	id := e.id
	if id == "" {
		id = "no error ID"
	}

	return fmt.Sprintf("zitadel: %s: status %d (%s)", e.operation, e.status, id)
}

func isZitadelError(err error, id string) bool {
	e, ok := errors.AsType[*zitadelError](err)

	return ok && e.id == id
}

// call sends one request as the machine user and decodes a 2xx answer into
// out, unless it is nil. Its errors name the operation, never the address
// called, which holds the user's ID, nor anything in either body.
func (z *Zitadel) call(ctx context.Context, operation, method, path string, in, out any) error {
	var body io.Reader

	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("zitadel: %s: encode the request: %w", operation, err)
		}

		body = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, z.apiURL+path, body)
	if err != nil {
		return fmt.Errorf("zitadel: %s: %w", operation, withoutURL(err))
	}

	req.Header.Set("Authorization", "Bearer "+z.token)
	req.Header.Set("Accept", "application/json")

	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := z.client.Do(req)
	if err != nil {
		return fmt.Errorf("zitadel: %s: %w", operation, withoutURL(err))
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, zitadelMaxResponse))
	if err != nil {
		return fmt.Errorf("zitadel: %s: read the answer: %w", operation, err)
	}

	if res.StatusCode < 200 || res.StatusCode > 299 {
		return &zitadelError{operation: operation, status: res.StatusCode, id: errorID(raw)}
	}

	if out == nil {
		return nil
	}

	if err := json.Unmarshal(raw, out); err != nil {
		// The decoder's error may quote the answer.
		return fmt.Errorf("zitadel: %s: the answer is not the expected JSON", operation)
	}

	return nil
}

// errorID returns the error ID in a Zitadel error answer, or "".
func errorID(raw []byte) string {
	var answer struct {
		Details []struct {
			ID string `json:"id"`
		} `json:"details"`
	}

	if json.Unmarshal(raw, &answer) != nil {
		return ""
	}

	for _, d := range answer.Details {
		if zitadelErrorID.MatchString(d.ID) {
			return d.ID
		}
	}

	return ""
}

// withoutURL drops the address from an HTTP client error.
func withoutURL(err error) error {
	if e, ok := errors.AsType[*url.Error](err); ok {
		return e.Err
	}

	return err
}

// splitName makes the given and family names Zitadel requires from a display
// name: its first word and the rest, or the one word twice.
func splitName(displayName string) (given, family string) {
	given, family, found := strings.Cut(displayName, " ")
	if !found {
		return displayName, displayName
	}

	return given, family
}
