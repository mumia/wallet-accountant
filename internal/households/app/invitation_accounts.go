package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

var (
	// ErrAccountCreationUnavailable is returned for creating an account
	// when no identity provisioning is configured.
	ErrAccountCreationUnavailable = errors.New("account creation unavailable")
	// ErrIdentityProviderUnavailable is returned when the OpenID Connect
	// provider failed. A claim already made stands, so the same request can
	// be retried.
	ErrIdentityProviderUnavailable = errors.New("identity provider unavailable")
)

// SetupEmailInterval is the least time between two setup emails for one
// claimed Invitation.
const SetupEmailInterval = time.Minute

// InvitationClaimState is what the holder of an Invitation code can do with
// it, beside redeeming it with an account they have.
type InvitationClaimState int

// The states of an Invitation that can still be redeemed.
const (
	// InvitationOpen is claimed by nobody.
	InvitationOpen InvitationClaimState = iota
	// InvitationClaimedPending is claimed for an identity with no
	// credential yet.
	InvitationClaimedPending
	// InvitationClaimedActive is claimed for an identity that has one.
	InvitationClaimedActive
)

// InvitationStatus is an Invitation as anyone holding its code sees it.
type InvitationStatus struct {
	State InvitationClaimState
	// AccountCreationAvailable is whether accounts can be created from
	// Invitations at all.
	AccountCreationAvailable bool
}

// InvitationAccounts creates accounts from Invitations, for people who have
// none at the OpenID Connect provider (ADR-0031). Its callers have no
// identity: holding the code is what lets them in.
type InvitationAccounts struct {
	store       *eventstore.Store
	invitations InvitationAggregate
	lookups     Lookups
	provisioner IdentityProvisioner
	issuer      string
	now         func() time.Time
	emails      *emailThrottle
}

// NewInvitationAccounts returns the InvitationAccounts service. issuer is
// the OIDC issuer of the identities the provisioner creates, and now the
// clock that judges Invitation expiry, which should be the store's too.
func NewInvitationAccounts(store *eventstore.Store, invitations InvitationAggregate, lookups Lookups,
	provisioner IdentityProvisioner, issuer string, now func() time.Time,
) *InvitationAccounts {
	return &InvitationAccounts{
		store: store, invitations: invitations, lookups: lookups, provisioner: provisioner, issuer: issuer, now: now,
		emails: &emailThrottle{now: now, sent: map[string]time.Time{}},
	}
}

// Lookup returns the state of the Invitation the code belongs to. A code
// that can't be redeemed gets ErrInvalidInvitation.
func (a *InvitationAccounts) Lookup(ctx context.Context, code string) (InvitationStatus, error) {
	invitation, err := a.byCode(ctx, domain.HashCode(code))
	if err != nil {
		return InvitationStatus{}, fmt.Errorf("look up invitation: %w", err)
	}

	status := InvitationStatus{AccountCreationAvailable: a.provisioner.Available()}

	if !invitation.Claimed() {
		return status, nil
	}

	status.State = InvitationClaimedPending

	// Nobody can tell without a provisioner: the claim is from before it
	// was turned off.
	if !status.AccountCreationAvailable {
		return status, nil
	}

	active, _, err := a.provisioner.HasAuthMethod(ctx, invitation.ClaimedSubject)
	if err != nil {
		return InvitationStatus{}, providerFailed(err)
	}

	if active {
		status.State = InvitationClaimedActive
	}

	return status, nil
}

// Create claims the Invitation for a new identity, creates that identity
// with the email as its login name, and has the provider email its owner a
// link to set a credential. The claim is committed before the provider
// creates anything, so of two people with one code only one gets an
// account; the other gets domain.ErrInvitationAlreadyClaimed.
//
// For an Invitation claimed by an identity with no credential yet, it is
// the resume: the email goes again to the address given first, and the one
// given now is used only if the identity was never created. Within
// SetupEmailInterval of the last email it does nothing.
func (a *InvitationAccounts) Create(ctx context.Context, code, email, displayName string) error {
	name, err := domain.NormalizeDisplayName(displayName)
	if err != nil {
		return err //nolint:wrapcheck // the domain's error
	}

	hash := domain.HashCode(code)

	invitation, err := a.byCode(ctx, hash)
	if err != nil {
		return fmt.Errorf("create account: %w", err)
	}

	if !a.provisioner.Available() {
		return ErrAccountCreationUnavailable
	}

	if invitation.Claimed() {
		return a.resume(ctx, authn.Identity{Issuer: invitation.ClaimedIssuer, Subject: invitation.ClaimedSubject},
			email, name)
	}

	taken, err := a.provisioner.LoginNameExists(ctx, email)
	if err != nil {
		return providerFailed(err)
	}

	if taken {
		return ErrLoginNameTaken
	}

	subject, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("identity id: %w", err)
	}

	claimant := authn.Identity{Issuer: a.issuer, Subject: subject.String()}

	// Reserved before the claim is visible, so a resume that finds it can't
	// create the identity first, with another email.
	a.emails.reserve(claimant.Subject)

	if err := a.claim(ctx, hash, claimant); err != nil {
		a.emails.release(claimant.Subject)

		return fmt.Errorf("claim invitation: %w", err)
	}

	return a.provision(ctx, claimant, email, name)
}

// resume sends the claimant another email, unless they have a credential or
// were sent one within SetupEmailInterval.
func (a *InvitationAccounts) resume(ctx context.Context, claimant authn.Identity, email, name string) error {
	active, _, err := a.provisioner.HasAuthMethod(ctx, claimant.Subject)
	if err != nil {
		return providerFailed(err)
	}

	if active {
		return domain.ErrInvitationAlreadyClaimed
	}

	if !a.emails.reserve(claimant.Subject) {
		return nil
	}

	return a.provision(ctx, claimant, email, name)
}

// provision creates the claimant's identity, unless it exists, and sends
// its setup email, which the caller has reserved. A login name somebody
// else took meanwhile releases the claim; any other failure leaves it.
func (a *InvitationAccounts) provision(ctx context.Context, claimant authn.Identity, email, name string) error {
	err := a.provisioner.CreateUser(ctx, claimant.Subject, email, name)
	if err == nil {
		err = a.provisioner.SendSetupEmail(ctx, claimant.Subject)
	}

	if err == nil {
		a.emails.markSent(claimant.Subject)

		return nil
	}

	a.emails.release(claimant.Subject)

	if !errors.Is(err, ErrLoginNameTaken) {
		return providerFailed(err)
	}

	if err := a.releaseClaim(ctx, claimant); err != nil {
		return fmt.Errorf("release claim: %w", err)
	}

	return ErrLoginNameTaken
}

// byCode returns the Invitation the code belongs to, if the code could be
// redeemed now by whoever may.
func (a *InvitationAccounts) byCode(ctx context.Context, hash domain.CodeHash) (domain.InvitationState, error) {
	var state domain.InvitationState

	err := a.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		found, ok, err := a.lookups.InvitationByCode(ctx, tx, hash)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if !ok {
			return ErrInvalidInvitation
		}

		if err := enterInvitation(ctx, tx, found); err != nil {
			return err
		}

		fold, ok, err := a.invitations.Folds.Load(ctx, tx, found.InvitationID)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if !ok {
			return ErrInvalidInvitation
		}

		state = fold.State

		return asInvalidInvitation(state.CheckCode(hash, a.now()))
	})

	return state, err //nolint:wrapcheck // its callers wrap it
}

// claim records the claim in the Invitation's scope, with no actor: the
// claimant is no User yet.
func (a *InvitationAccounts) claim(ctx context.Context, hash domain.CodeHash, claimant authn.Identity) error {
	//nolint:wrapcheck // its caller wraps it
	return a.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		found, ok, err := a.lookups.InvitationByCode(ctx, tx, hash)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if !ok {
			return ErrInvalidInvitation
		}

		if err := enterInvitation(ctx, tx, found); err != nil {
			return err
		}

		_, err = a.invitations.Execute(ctx, tx, found.InvitationID, domain.ClaimInvitation{
			CodeHash: hash, Issuer: claimant.Issuer, Subject: claimant.Subject, At: a.now(),
		})

		return asInvalidInvitation(err)
	})
}

// releaseClaim gives up the claimant's claim, if it still holds one.
func (a *InvitationAccounts) releaseClaim(ctx context.Context, claimant authn.Identity) error {
	//nolint:wrapcheck // its caller wraps it
	return a.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		found, ok, err := a.lookups.InvitationByClaim(ctx, tx, claimant)
		if err != nil || !ok {
			return err //nolint:wrapcheck // the adapter's error
		}

		if err := enterInvitation(ctx, tx, found); err != nil {
			return err
		}

		_, err = a.invitations.Execute(ctx, tx, found.InvitationID,
			domain.ReleaseInvitationClaim{Issuer: claimant.Issuer, Subject: claimant.Subject})

		return err //nolint:wrapcheck // the runtime's error
	})
}

// enterInvitation sets the transaction to the scope the Invitation is in:
// its Realm and, for one to a Household, that Household.
func enterInvitation(ctx context.Context, tx *eventstore.Tx, invitation InvitationCode) error {
	if invitation.RealmID == uuid.Nil {
		return ErrInvalidInvitation
	}

	if err := tx.SetRealm(ctx, invitation.RealmID); err != nil {
		return err //nolint:wrapcheck // already wrapped by the runtime
	}

	if invitation.HouseholdID == uuid.Nil {
		return nil
	}

	return tx.SetHousehold(ctx, invitation.HouseholdID) //nolint:wrapcheck // already wrapped by the runtime
}

func providerFailed(err error) error {
	return fmt.Errorf("%w: %w", ErrIdentityProviderUnavailable, err)
}

// emailThrottle allows one setup email per SetupEmailInterval to each
// claimant, and so for each claimed Invitation. It is kept in memory, so a
// restart forgets it and each API process counts its own (ADR-0031).
type emailThrottle struct {
	now  func() time.Time
	mu   sync.Mutex
	sent map[string]time.Time
}

// reserve reports whether the subject may be sent an email now, and if so
// keeps anyone else from sending one.
func (t *emailThrottle) reserve(subject string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()

	for s, at := range t.sent {
		if now.Sub(at) >= SetupEmailInterval {
			delete(t.sent, s)
		}
	}

	if _, ok := t.sent[subject]; ok {
		return false
	}

	t.sent[subject] = now

	return true
}

// markSent starts the subject's interval again, now that the email is sent.
func (t *emailThrottle) markSent(subject string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.sent[subject] = t.now()
}

// release forgets a reservation whose email was not sent.
func (t *emailThrottle) release(subject string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	delete(t.sent, subject)
}
