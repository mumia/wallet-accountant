// Package idp holds the adapters of the identity provisioning port, which
// creates identities at the OpenID Connect provider (ADR-0031).
package idp

import (
	"context"
	"errors"

	"github.com/mumia/wallet-accountant/internal/households/app"
)

// ErrDisabled is returned by every operation of Disabled.
var ErrDisabled = errors.New("identity provisioning is not configured")

// Disabled is the provisioner when none is configured, as with any OpenID
// Connect provider the app has no adapter for: no account can be created.
type Disabled struct{}

var _ app.IdentityProvisioner = Disabled{}

// Available implements app.IdentityProvisioner.
func (Disabled) Available() bool { return false }

// LoginNameExists implements app.IdentityProvisioner.
func (Disabled) LoginNameExists(context.Context, string) (bool, error) { return false, ErrDisabled }

// CreateUser implements app.IdentityProvisioner.
func (Disabled) CreateUser(context.Context, string, string, string) error { return ErrDisabled }

// HasAuthMethod implements app.IdentityProvisioner.
func (Disabled) HasAuthMethod(context.Context, string) (has, exists bool, err error) {
	return false, false, ErrDisabled
}

// SendSetupEmail implements app.IdentityProvisioner.
func (Disabled) SendSetupEmail(context.Context, string) error { return ErrDisabled }

// DeleteUser implements app.IdentityProvisioner.
func (Disabled) DeleteUser(context.Context, string) error { return ErrDisabled }
