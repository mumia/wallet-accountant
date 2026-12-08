package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// ErrOperatorAdmission is returned for revoking an Operator's Admission:
// they must be demoted first.
var ErrOperatorAdmission = errors.New("an operator's admission can't be revoked")

// LastMemberError is returned for revoking the Admission of the last
// member of a Household of the Realm, which it names: no Household is left
// without members. It is ErrLastMember.
type LastMemberError struct {
	HouseholdID uuid.UUID
	Name        string
}

func (e *LastMemberError) Error() string {
	return fmt.Sprintf("the last member of household %q (%s)", e.Name, e.HouseholdID)
}

// Unwrap makes a LastMemberError ErrLastMember.
func (*LastMemberError) Unwrap() error { return ErrLastMember }

// Revoke revokes the User's Admission to the Realm the request names, as
// one of its Operators, and removes them from every Household of theirs in
// it, in one transaction (consistency map: Revoke Admission; ADR-0030):
//
//  1. It locks the Admission (LockAdmission), so a concurrent promotion
//     or redemption of a Household code by the User waits for it, or it
//     for them. It refuses an Operator's Admission (ErrOperatorAdmission), then
//     checks every Household of theirs before changing anything, and
//     refuses if they are the last member of one (a *LastMemberError),
//     as it does if one becomes so meanwhile, by another member leaving.
//  2. It records admission.revoked in Realm scope.
//  3. It removes the member from each Household in that Household's scope,
//     with the Operator as actor, so each raises the usual MEMBER_REMOVED
//     Notification.
//  4. It raises ADMISSION_REVOKED in Realm scope.
//
// A User with no Admission to the Realm gets ErrNotAdmitted.
func (r *Realms) Revoke(ctx context.Context, id authn.Identity, user uuid.UUID) error {
	err := r.access().asOperator(ctx, id, func(ctx context.Context, tx *eventstore.Tx, realm, operator uuid.UUID) error {
		// Serialized with a promotion, which checks the Admission, and with
		// a redemption joining a Household, so every check below reads
		// what they committed.
		if err := r.lookups.LockAdmission(ctx, tx, user, LockExclusive); err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		admission, _, err := r.admissions.Folds.Load(ctx, tx, AdmissionID(realm, user))
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		isOperator, err := r.lookups.IsOperator(ctx, tx, user)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		revoke := domain.RevokeAdmission{Operator: isOperator}
		if _, err := domain.Admission.Decide(admission.State, revoke); err != nil {
			return asRevokeRefusal(err)
		}

		households, err := r.memberships.HouseholdsOf(ctx, tx, user)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if err := r.checkNotLastMember(ctx, tx, households); err != nil {
			return err
		}

		if _, err := r.admissions.Execute(ctx, tx, AdmissionID(realm, user), revoke); err != nil {
			return asRevokeRefusal(err)
		}

		for _, household := range households {
			if err := tx.SetHousehold(ctx, household); err != nil {
				return err //nolint:wrapcheck // already wrapped by the runtime
			}

			_, err := r.households.Execute(ctx, tx, household, domain.RemoveMember{UserID: user})
			if errors.Is(err, domain.ErrLastMember) {
				// Another member left after the check: nothing is revoked.
				return r.lastMember(ctx, tx, household)
			}

			if err != nil {
				return fmt.Errorf("remove from household %s: %w", household, err)
			}
		}

		if err := tx.SetHousehold(ctx, uuid.Nil); err != nil {
			return err //nolint:wrapcheck // already wrapped by the runtime
		}

		return r.raise(ctx, tx, domain.RaiseAdmissionRevoked{MemberID: user, RevokedBy: operator})
	})
	if err != nil {
		return fmt.Errorf("revoke admission of %s: %w", user, err)
	}

	return nil
}

// checkNotLastMember checks, in each Household's scope, that the User is
// not its last member, and sets the transaction back to Realm scope.
func (r *Realms) checkNotLastMember(ctx context.Context, tx *eventstore.Tx, households []uuid.UUID) error {
	for _, household := range households {
		if err := tx.SetHousehold(ctx, household); err != nil {
			return err //nolint:wrapcheck // already wrapped by the runtime
		}

		fold, _, err := r.households.Folds.Load(ctx, tx, household)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if len(fold.State.Members) <= 1 {
			return &LastMemberError{HouseholdID: household, Name: fold.State.Name}
		}
	}

	return tx.SetHousehold(ctx, uuid.Nil) //nolint:wrapcheck // already wrapped by the runtime
}

// lastMember is the *LastMemberError for the Household the transaction is
// set to, naming it.
func (r *Realms) lastMember(ctx context.Context, tx *eventstore.Tx, household uuid.UUID) error {
	fold, _, err := r.households.Folds.Load(ctx, tx, household)
	if err != nil {
		return err //nolint:wrapcheck // the adapter's error
	}

	return &LastMemberError{HouseholdID: household, Name: fold.State.Name}
}

func asRevokeRefusal(err error) error {
	switch {
	case errors.Is(err, domain.ErrNotAdmitted):
		return ErrNotAdmitted
	case errors.Is(err, domain.ErrOperatorAdmission):
		return ErrOperatorAdmission
	default:
		return err
	}
}
