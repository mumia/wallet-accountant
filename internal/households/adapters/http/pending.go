package http

import (
	"context"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// The operations and fields below are in the contract but not implemented
// yet: each answers 501 until its ticket in .scratch/realms lands. Naming a
// Realm (realm_name) on createRegistration and createRedemption waits for
// ticket 02 too.

// placeholderRealm is the Realm every redemption answers with until codes
// have a Realm (ticket 02).
func placeholderRealm() oas.Realm {
	return oas.Realm{ID: uuid.MustParse(httpapi.PlaceholderRealmID), Name: "Realm"}
}

// ListRealms implements listRealms (ticket 03).
func (h *Handler) ListRealms(context.Context) (oas.ListRealmsRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// GetRealm implements getRealm (ticket 03).
func (h *Handler) GetRealm(context.Context, oas.GetRealmParams) (oas.GetRealmRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// ChangeRealm implements changeRealm (ticket 03).
func (h *Handler) ChangeRealm(context.Context, *oas.RealmChange, oas.ChangeRealmParams) (oas.ChangeRealmRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// ListAdmissions implements listAdmissions (ticket 04).
func (h *Handler) ListAdmissions(context.Context, oas.ListAdmissionsParams) (oas.ListAdmissionsRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// PromoteOperator implements promoteOperator (ticket 04).
func (h *Handler) PromoteOperator(context.Context, oas.PromoteOperatorParams) (oas.PromoteOperatorRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// DemoteOperator implements demoteOperator (ticket 04).
func (h *Handler) DemoteOperator(context.Context, oas.DemoteOperatorParams) (oas.DemoteOperatorRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// ListRealmNotifications implements listRealmNotifications (ticket 04).
func (h *NotificationHandler) ListRealmNotifications(context.Context, oas.ListRealmNotificationsParams,
) (oas.ListRealmNotificationsRes, error) {
	return nil, httpapi.ErrNotImplemented
}

// MarkRealmNotificationRead implements markRealmNotificationRead (ticket 04).
func (h *NotificationHandler) MarkRealmNotificationRead(context.Context, oas.MarkRealmNotificationReadParams,
) (oas.MarkRealmNotificationReadRes, error) {
	return nil, httpapi.ErrNotImplemented
}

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
