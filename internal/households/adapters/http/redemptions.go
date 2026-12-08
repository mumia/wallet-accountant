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

// CreateRedemption implements createRedemption: redeeming an Invitation as a
// User. Until ticket 02 of .scratch/realms, it redeems Invitations to a
// Household only, as Join Household.
func (h *Handler) CreateRedemption(ctx context.Context, req *oas.RedemptionCreation, _ oas.CreateRedemptionParams,
) (oas.CreateRedemptionRes, error) {
	id, ok := authn.IdentityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}

	if req.RealmName.Set {
		return nil, httpapi.ErrNotImplemented // naming a Realm comes with ticket 02
	}

	joined, err := h.users.Join(ctx, id, string(req.InvitationCode))

	switch {
	case errors.Is(err, app.ErrRegistrationRequired):
		return new(oas.CreateRedemptionForbidden(registrationRequired())), nil
	case errors.Is(err, app.ErrInvalidInvitation):
		return new(oas.CreateRedemptionUnprocessableEntity(invalidInvitation())), nil
	case errors.Is(err, app.ErrAlreadyAMember):
		p := httpapi.Problem(http.StatusConflict, AlreadyAMemberType, "Already a member",
			"You are already a member of this Household. The Invitation code is still unused.")

		return new(oas.CreateRedemptionConflict(p)), nil
	case err != nil:
		return nil, fmt.Errorf("create redemption: %w", err)
	}

	// The response holds the Household's data, so a replay of it is stored
	// in that Household's scope.
	httpapi.ResponseBelongsTo(ctx, joined.ID)

	return redemptionResponse(joined), nil
}

// redemptionResponse answers a redemption with the Realm and the Household
// joined, if it has an ID. Until codes have a Realm (ticket 02), the Realm is
// placeholderRealm.
func redemptionResponse(joined app.Household) *oas.Redemption {
	out := &oas.Redemption{Realm: placeholderRealm()}
	if joined.ID != uuid.Nil {
		out.Household = oas.NewOptHousehold(*householdResponse(joined))
	}

	return out
}
