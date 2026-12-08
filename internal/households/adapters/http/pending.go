package http

import (
	"context"

	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// The operations below are in the contract but not implemented yet: each
// answers 501 until its ticket in .scratch/realms lands.

// CreateRealmInvitation implements createRealmInvitation (ticket 05).
func (h *InvitationHandler) CreateRealmInvitation(context.Context, oas.CreateRealmInvitationParams,
) (oas.CreateRealmInvitationRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// ListRealmInvitations implements listRealmInvitations (ticket 05).
func (h *InvitationHandler) ListRealmInvitations(context.Context, oas.ListRealmInvitationsParams,
) (oas.ListRealmInvitationsRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// RevokeRealmInvitation implements revokeRealmInvitation (ticket 05).
func (h *InvitationHandler) RevokeRealmInvitation(context.Context, oas.RevokeRealmInvitationParams,
) (oas.RevokeRealmInvitationRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// RevokeAdmission implements revokeAdmission (ticket 06).
func (h *Handler) RevokeAdmission(context.Context, oas.RevokeAdmissionParams) (oas.RevokeAdmissionRes, error) {
	return nil, httpapi.ErrNotImplemented
}
