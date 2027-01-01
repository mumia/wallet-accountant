package http

import (
	"context"

	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// The operations below are in the contract but not implemented yet: each
// answers 501 until its ticket in .scratch/invite-creates-account lands.

// CreateInvitationLookup implements createInvitationLookup (ticket 02).
func (h *Handler) CreateInvitationLookup(context.Context, *oas.InvitationLookupCreation,
) (oas.CreateInvitationLookupRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// CreateInvitationAccount implements createInvitationAccount (ticket 02,
// and ticket 04 for the Zitadel adapter behind it).
func (h *Handler) CreateInvitationAccount(context.Context, *oas.InvitationAccountCreation,
) (oas.CreateInvitationAccountRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// registerClaimed is createRegistration without a code: it redeems the
// Invitation the caller's identity claimed (ticket 02).
func (h *Handler) registerClaimed() (oas.CreateRegistrationRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// redeemClaimed is createRedemption without a code: it redeems the
// Invitation the caller's identity claimed (ticket 02).
func (h *Handler) redeemClaimed() (oas.CreateRedemptionRes, error) {
	return nil, httpapi.ErrNotImplemented
}
