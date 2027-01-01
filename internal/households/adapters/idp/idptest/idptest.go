// Package idptest is the in-memory implementation of the identity
// provisioning port, for tests. It behaves as the port says an OpenID
// Connect provider does, and records what it was asked.
package idptest

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/mumia/wallet-accountant/internal/households/app"
)

var errNoUser = errors.New("idptest: no such user")

// User is an identity the provider created.
type User struct {
	ID          string
	Email       string
	DisplayName string
	// HasCredential is whether the person set a password.
	HasCredential bool
}

// Provider is an in-memory identity provider. It is safe for concurrent use.
type Provider struct {
	mu             sync.Mutex
	users          []User
	emails         []string
	createCalls    int
	failure        error
	emailFailure   error
	beforeCreate   func()
	afterDelete    func()
	deleteFailures map[string]error
}

var _ app.IdentityProvisioner = (*Provider)(nil)

// New returns a Provider with no users.
func New() *Provider { return &Provider{} }

// Fail makes every operation return err, until it is called with nil.
func (p *Provider) Fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.failure = err
}

// FailEmails makes SendSetupEmail return err, until it is called with nil.
func (p *Provider) FailEmails(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.emailFailure = err
}

// BeforeCreate runs fn at the start of every CreateUser call, before it
// looks at the users.
func (p *Provider) BeforeCreate(fn func()) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.beforeCreate = fn
}

// AfterDelete runs fn at the end of every successful DeleteUser call.
func (p *Provider) AfterDelete(fn func()) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.afterDelete = fn
}

// FailDeleting makes deleting the user return err, until it is called with
// nil.
func (p *Provider) FailDeleting(id string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.deleteFailures == nil {
		p.deleteFailures = map[string]error{}
	}

	p.deleteFailures[id] = err
}

// AddUser adds a user the application didn't create.
func (p *Provider) AddUser(u User) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.users = append(p.users, u)
}

// SetCredential does what opening the emailed link and setting a password
// does.
func (p *Provider) SetCredential(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if i := p.index(id); i >= 0 {
		p.users[i].HasCredential = true
	}
}

// Users returns every user, oldest first.
func (p *Provider) Users() []User {
	p.mu.Lock()
	defer p.mu.Unlock()

	return slices.Clone(p.users)
}

// Emails returns the address of every setup email sent, oldest first.
func (p *Provider) Emails() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return slices.Clone(p.emails)
}

// CreateCalls returns how often CreateUser was called.
func (p *Provider) CreateCalls() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.createCalls
}

// Available implements app.IdentityProvisioner.
func (*Provider) Available() bool { return true }

// LoginNameExists implements app.IdentityProvisioner.
func (p *Provider) LoginNameExists(_ context.Context, email string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.hasEmail(email), p.failure
}

// CreateUser implements app.IdentityProvisioner.
func (p *Provider) CreateUser(_ context.Context, id, email, displayName string) error {
	p.mu.Lock()
	p.createCalls++
	before := p.beforeCreate
	p.mu.Unlock()

	if before != nil {
		before()
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	switch {
	case p.failure != nil:
		return p.failure
	case p.index(id) >= 0:
		return nil
	case p.hasEmail(email):
		return app.ErrLoginNameTaken
	}

	p.users = append(p.users, User{ID: id, Email: email, DisplayName: displayName})

	return nil
}

// HasAuthMethod implements app.IdentityProvisioner.
func (p *Provider) HasAuthMethod(_ context.Context, id string) (has, exists bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	i := p.index(id)

	return i >= 0 && p.users[i].HasCredential, i >= 0, p.failure
}

// DeleteUser implements app.IdentityProvisioner.
func (p *Provider) DeleteUser(_ context.Context, id string) error {
	p.mu.Lock()

	err := errors.Join(p.failure, p.deleteFailures[id])
	if err == nil {
		p.users = slices.DeleteFunc(p.users, func(u User) bool { return u.ID == id })
	}

	after := p.afterDelete
	p.mu.Unlock()

	if err == nil && after != nil {
		after()
	}

	return err
}

// SendSetupEmail implements app.IdentityProvisioner.
func (p *Provider) SendSetupEmail(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := errors.Join(p.failure, p.emailFailure); err != nil {
		return err
	}

	i := p.index(id)
	if i < 0 {
		return errNoUser
	}

	p.emails = append(p.emails, p.users[i].Email)

	return nil
}

func (p *Provider) index(id string) int {
	return slices.IndexFunc(p.users, func(u User) bool { return u.ID == id })
}

func (p *Provider) hasEmail(email string) bool {
	return slices.ContainsFunc(p.users, func(u User) bool { return u.Email == email })
}
