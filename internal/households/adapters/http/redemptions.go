package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// AlreadyAMemberType is for redeeming an Invitation to a Household the User
// already belongs to.
const AlreadyAMemberType = "/problems/already-a-member"

// AlreadyAdmittedType is for redeeming an Invitation to a Realm alone that
// the User is already admitted to.
const AlreadyAdmittedType = "/problems/already-admitted"

// AlreadyOperatorType is for redeeming a Realm's recovery Invitation as one
// of its Operators.
const AlreadyOperatorType = "/problems/already-operator"

// CreateRedemption implements createRedemption: redeeming an Invitation of
// any kind as a User.
func (h *Handler) CreateRedemption(ctx context.Context, req *oas.RedemptionCreation, _ oas.CreateRedemptionParams,
) (oas.CreateRedemptionRes, error) {
	id, ok := authn.IdentityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}

	// Without a code, it redeems the Invitation the identity claimed: the
	// contract refuses an empty one.
	redeemed, err := h.users.Redeem(ctx, id, string(req.InvitationCode.Or("")), string(req.RealmName.Or("")))

	switch {
	case errors.Is(err, app.ErrRegistrationRequired):
		return new(oas.CreateRedemptionForbidden(registrationRequired())), nil
	case errors.Is(err, app.ErrInvalidInvitation):
		return new(oas.CreateRedemptionUnprocessableEntity(invalidInvitation())), nil
	case errors.Is(err, app.ErrAlreadyAMember):
		p := httpapi.Problem(http.StatusConflict, AlreadyAMemberType, "Already a member",
			"You are already a member of this Household. The Invitation code is still unused.")

		return new(oas.CreateRedemptionConflict(p)), nil
	case errors.Is(err, app.ErrAlreadyAdmitted):
		p := httpapi.Problem(http.StatusConflict, AlreadyAdmittedType, "Already admitted",
			"You are already admitted to this Realm. The Invitation code is still unused.")

		return new(oas.CreateRedemptionConflict(p)), nil
	case errors.Is(err, app.ErrAlreadyOperator):
		p := httpapi.Problem(http.StatusConflict, AlreadyOperatorType, "Already an Operator",
			"You are already an Operator of this Realm. The recovery code is still unused.")

		return new(oas.CreateRedemptionConflict(p)), nil
	case errors.Is(err, app.ErrRealmNameRequired):
		return new(oas.CreateRedemptionUnprocessableEntity(realmNameRequired())), nil
	case errors.Is(err, app.ErrInvalidRealm):
		return new(oas.CreateRedemptionUnprocessableEntity(blankRealmName())), nil
	case err != nil:
		return nil, fmt.Errorf("create redemption: %w", err)
	}

	return redemptionResponse(ctx, redeemed), nil
}

// redemptionResponse answers a redemption with the Realm and the Household
// joined, if it has an ID. The response is stored for a replay in that
// Household's scope, or else in the Realm's, whose data it holds.
func redemptionResponse(ctx context.Context, redeemed app.Redeemed) *oas.Redemption {
	out := &oas.Redemption{Realm: *realmResponse(redeemed.Realm)}
	httpapi.ResponseBelongsTo(ctx, redeemed.Realm.ID, uuid.Nil)

	if joined := redeemed.Household; joined.ID != uuid.Nil {
		httpapi.ResponseBelongsTo(ctx, joined.RealmID, joined.ID)
		out.Household = oas.NewOptHousehold(*householdResponse(joined))
	}

	return out
}
