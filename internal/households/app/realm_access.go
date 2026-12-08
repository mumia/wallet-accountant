package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// ErrOperatorRequired is returned for an Operator-only operation called by
// a User who is admitted to the Realm but isn't one of its Operators. A
// caller not admitted to it gets ErrRealmNotFound instead, so Realms can't
// be discovered (ADR-0030).
var ErrOperatorRequired = errors.New("operator required")

// realmAccess runs a request in the Realm its path names, as its caller,
// once the caller may: it is the one place that checks a caller's
// Admission to a Realm (inRealm) and that they are one of its Operators
// (asOperator). Every Realm-scoped operation outside a Household goes
// through it, and every Operator-only one through asOperator.
type realmAccess struct {
	store  *eventstore.Store
	users  Lookups
	realms RealmLookups
}

// inRealm runs fn as the caller in one database transaction, set to the
// Realm the request names once the caller's Admission to it is checked
// (ADR-0030). An Unregistered caller gets ErrRegistrationRequired, and one
// not admitted to the Realm ErrRealmNotFound. fn gets the Realm and the
// caller's User, who is the transaction's actor.
func (a realmAccess) inRealm(ctx context.Context, id authn.Identity,
	fn func(ctx context.Context, tx *eventstore.Tx, realm, user uuid.UUID) error,
) error {
	realm, err := realmFrom(ctx)
	if err != nil {
		return err
	}

	return a.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error { //nolint:wrapcheck // its callers wrap it
		user, ok, err := a.users.UserByIdentity(ctx, tx, id)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if !ok {
			return ErrRegistrationRequired
		}

		tx.SetActor(user.ID)

		if err := tx.SetRealm(ctx, realm); err != nil {
			return err //nolint:wrapcheck // already wrapped by the runtime
		}

		admitted, err := a.realms.IsAdmitted(ctx, tx, user.ID)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if !admitted {
			if err := tx.SetRealm(ctx, uuid.Nil); err != nil {
				return err //nolint:wrapcheck // already wrapped by the runtime
			}

			anywhere, err := admittedAnywhere(ctx, tx, a.realms, user.ID)
			if err != nil {
				return err
			}

			if !anywhere {
				return ErrRegistrationRequired
			}

			return ErrRealmNotFound
		}

		return fn(ctx, tx, realm, user.ID)
	})
}

// asOperator is inRealm for an Operator-only operation: the caller must
// also be one of the Realm's Operators, or gets ErrOperatorRequired. The
// HTTP adapter answers that with 403 /problems/operator-required, and
// ErrRealmNotFound and ErrRegistrationRequired with 404.
func (a realmAccess) asOperator(ctx context.Context, id authn.Identity,
	fn func(ctx context.Context, tx *eventstore.Tx, realm, operator uuid.UUID) error,
) error {
	return a.inRealm(ctx, id, func(ctx context.Context, tx *eventstore.Tx, realm, user uuid.UUID) error {
		operator, err := a.realms.IsOperator(ctx, tx, user)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if !operator {
			return ErrOperatorRequired
		}

		return fn(ctx, tx, realm, user)
	})
}
