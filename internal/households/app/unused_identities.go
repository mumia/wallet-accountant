package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// UnusedIdentitiesSweep is the name of the worker sweep that deletes the
// identities people created from an Invitation and never used.
const UnusedIdentitiesSweep = "households.unused-identities"

const (
	// UnusedIdentityLifetime is how long after the claim an identity with no
	// credential is deleted. Every link to set one is dead by then.
	UnusedIdentityLifetime = 7 * 24 * time.Hour
	// NeverJoinedAfter is how long after the claim an identity with a
	// credential is reported. It is never deleted: its owner may be waiting
	// for a new Invitation.
	NeverJoinedAfter = 30 * 24 * time.Hour
)

// UnusedIdentities is the households.unused-identities sweep (ADR-0031).
type UnusedIdentities struct {
	store       *eventstore.Store
	invitations InvitationAggregate
	lookups     Lookups
	provisioner IdentityProvisioner
	issuer      string
	now         func() time.Time
}

// NewUnusedIdentities returns the sweep. issuer is the OIDC issuer of the
// identities the provisioner creates: those of any other are left alone,
// since the provisioner would say they don't exist. now judges how old a
// claim is, and should be the store's clock too.
func NewUnusedIdentities(store *eventstore.Store, invitations InvitationAggregate, lookups Lookups,
	provisioner IdentityProvisioner, issuer string, now func() time.Time,
) *UnusedIdentities {
	return &UnusedIdentities{
		store: store, invitations: invitations, lookups: lookups, provisioner: provisioner, issuer: issuer, now: now,
	}
}

// SweptIdentities are the subjects of the identities a sweep dealt with.
type SweptIdentities struct {
	// Deleted are those it deleted, or found gone.
	Deleted []string
	// NeverJoined are those it kept, whose owners set a credential and
	// didn't join within NeverJoinedAfter.
	NeverJoined []string
}

// Sweep deals with the identity of every claim that can't be redeemed any
// more and is at least UnusedIdentityLifetime old, unless the identity has
// a User: one with no credential is deleted, and one that is gone from the
// provider is recorded as deleted. The provider is called with no
// transaction open, so a deletion that could not be recorded is found gone
// and recorded by the next sweep. It returns the errors of the claims it
// couldn't deal with, after dealing with the others.
func (u *UnusedIdentities) Sweep(ctx context.Context) (SweptIdentities, error) {
	var (
		swept       SweptIdentities
		invitations []InvitationCode
	)

	err := u.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		var err error

		invitations, err = u.lookups.WithUnsettledClaims(ctx, tx)

		return err //nolint:wrapcheck // the adapter's error
	})
	if err != nil {
		return swept, fmt.Errorf("sweep unused identities: %w", err)
	}

	var errs []error

	for _, invitation := range invitations {
		claims, err := u.unused(ctx, invitation)
		if err != nil {
			errs = append(errs, fmt.Errorf("invitation %s: %w", invitation.InvitationID, err))
		}

		for _, claim := range claims {
			if ctx.Err() != nil {
				return swept, errors.Join(append(errs, ctx.Err())...)
			}

			if err := u.settle(ctx, invitation, claim, &swept); err != nil {
				errs = append(errs, fmt.Errorf("identity %s: %w", claim.Subject, err))
			}
		}
	}

	if err := errors.Join(errs...); err != nil {
		return swept, fmt.Errorf("sweep unused identities: %w", err)
	}

	return swept, nil
}

// unused returns the Invitation's claims that are old enough to deal with
// and whose identity has no User.
func (u *UnusedIdentities) unused(ctx context.Context, invitation InvitationCode) ([]domain.Claim, error) {
	var ended []domain.Claim

	err := u.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		if err := enterInvitation(ctx, tx, invitation); err != nil {
			return err
		}

		state, _, err := u.invitations.Load(ctx, tx, invitation.InvitationID)
		ended = state.EndedClaims(u.now())

		return err //nolint:wrapcheck // already wrapped by the runtime
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // its caller wraps it
	}

	var unused []domain.Claim

	// Users are in instance scope, which the transaction above has left.
	err = u.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		unused = nil // a retried attempt starts afresh

		for _, claim := range ended {
			if claim.Issuer != u.issuer || u.age(claim) < UnusedIdentityLifetime {
				continue
			}

			_, joined, err := u.lookups.UserByIdentity(ctx, tx, authn.Identity{Issuer: claim.Issuer, Subject: claim.Subject})
			if err != nil {
				return err //nolint:wrapcheck // the adapter's error
			}

			if !joined {
				unused = append(unused, claim)
			}
		}

		return nil
	})

	return unused, err //nolint:wrapcheck // its caller wraps it
}

// settle deletes the claim's identity if it has no credential, and records
// one that is gone. It adds what it did to swept.
func (u *UnusedIdentities) settle(ctx context.Context, invitation InvitationCode, claim domain.Claim,
	swept *SweptIdentities,
) error {
	has, exists, err := u.provisioner.HasAuthMethod(ctx, claim.Subject)
	if err != nil {
		return providerFailed(err)
	}

	if has {
		if u.age(claim) >= NeverJoinedAfter {
			swept.NeverJoined = append(swept.NeverJoined, claim.Subject)
		}

		return nil
	}

	if exists {
		if err := u.provisioner.DeleteUser(ctx, claim.Subject); err != nil {
			return providerFailed(err)
		}
	}

	err = u.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		if err := enterInvitation(ctx, tx, invitation); err != nil {
			return err
		}

		_, err := u.invitations.Execute(ctx, tx, invitation.InvitationID,
			domain.RecordIdentityDeleted{Issuer: claim.Issuer, Subject: claim.Subject})

		return err //nolint:wrapcheck // the runtime's error
	})
	if err != nil {
		return fmt.Errorf("record the deletion: %w", err)
	}

	swept.Deleted = append(swept.Deleted, claim.Subject)

	return nil
}

func (u *UnusedIdentities) age(claim domain.Claim) time.Duration { return u.now().Sub(claim.At) }
