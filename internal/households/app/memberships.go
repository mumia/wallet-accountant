package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// ErrAlreadyAMember is returned for joining a Household the User already
// belongs to with a code that could be redeemed. The transaction is rolled
// back, so the code stays unused.
var ErrAlreadyAMember = errors.New("already a member of the household")

// join sets the transaction to the Invitation's Household, adds the User as
// a member, then redeems the Invitation: the Join Household part of a
// redemption (consistency map). The transaction must be set to the
// Invitation's Realm, with the User as its actor. A code that can't be redeemed
// gets ErrInvalidInvitation even from a member of its Household, so the
// refusal never reveals a revoked, expired or redeemed code; a member with
// a code that can be redeemed gets ErrAlreadyAMember, and the caller's
// rollback leaves it unused.
func (u *Users) join(ctx context.Context, tx *eventstore.Tx, user uuid.UUID, hash domain.CodeHash, code InvitationCode,
) (Household, error) {
	if err := tx.SetHousehold(ctx, code.HouseholdID); err != nil {
		return Household{}, err //nolint:wrapcheck // already wrapped by the runtime
	}

	added, err := u.aggs.Households.Execute(ctx, tx, code.HouseholdID,
		domain.AddMember{UserID: user, InvitationID: code.InvitationID})

	member := errors.Is(err, domain.ErrAlreadyAMember)

	switch {
	case member:
		// Redeemed below only to check the code, which a refusal of an
		// unusable one must not reveal; the transaction is rolled back.
	case errors.Is(err, domain.ErrHouseholdNotCreated):
		return Household{}, fmt.Errorf("%w: %w", ErrInvalidInvitation, err)
	case err != nil:
		return Household{}, err //nolint:wrapcheck // already wrapped by the runtime
	}

	if _, err := u.aggs.Invitations.Execute(ctx, tx, code.InvitationID,
		domain.RedeemInvitation{CodeHash: hash, UserID: user, At: tx.Now()}); err != nil {
		return Household{}, asInvalidInvitation(err)
	}

	if member {
		return Household{}, ErrAlreadyAMember
	}

	return Household{
		ID: code.HouseholdID, RealmID: code.RealmID, Name: added.State.Name, BaseCurrency: added.State.BaseCurrency,
	}, nil
}
