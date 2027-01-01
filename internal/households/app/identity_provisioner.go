package app

import (
	"context"
	"errors"
)

// ErrLoginNameTaken is returned for creating an account with an email that
// is already another account's login name.
var ErrLoginNameTaken = errors.New("login name taken")

// IdentityProvisioner creates identities at the OpenID Connect provider for
// people who accept an Invitation without an account (ADR-0031). It is
// optional: without one configured, people sign in with an account they
// already have. No password, code or link ever passes through it, and its
// errors never hold an email or a display name, because they are logged.
type IdentityProvisioner interface {
	// Available reports whether identities can be created at all.
	Available() bool
	// LoginNameExists reports whether the email is already a login name.
	LoginNameExists(ctx context.Context, email string) (bool, error)
	// CreateUser creates a user whose OIDC subject is id, with the email as
	// login name and no credential. It is idempotent: when a user with id
	// exists, whatever its email, it changes nothing and succeeds. It
	// returns ErrLoginNameTaken only when no user with id exists and the
	// email is another user's.
	CreateUser(ctx context.Context, id, email, displayName string) error
	// HasAuthMethod reports whether the user has set a credential, and
	// whether the user exists at all. One who doesn't has none.
	HasAuthMethod(ctx context.Context, id string) (has, exists bool, err error)
	// SendSetupEmail has the provider email the user a new link to set a
	// credential, which invalidates the previous one. The link is never
	// returned.
	SendSetupEmail(ctx context.Context, id string) error
	// DeleteUser deletes the user. One who doesn't exist counts as deleted,
	// but only when the provider says so: a provider that won't tell, for
	// example because the credentials lack the rights, is an error.
	DeleteUser(ctx context.Context, id string) error
}
