package http

import (
	"context"

	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// The operations below are in the contract but not implemented yet: each
// answers 501 until its ticket in .scratch/realms lands.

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

// RevokeAdmission implements revokeAdmission (ticket 06).
func (h *Handler) RevokeAdmission(context.Context, oas.RevokeAdmissionParams) (oas.RevokeAdmissionRes, error) {
	return nil, httpapi.ErrNotImplemented
}
