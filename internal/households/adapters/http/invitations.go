package http

import (
	"context"
	"errors"
	"fmt"

	"github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// InvitationHandler implements the Invitation operations of oas.Handler.
type InvitationHandler struct {
	invitations *app.Invitations
}

// NewInvitationHandler returns the Invitations HTTP adapter.
func NewInvitationHandler(invitations *app.Invitations) *InvitationHandler {
	return &InvitationHandler{invitations: invitations}
}

// CreateInvitation implements createInvitation. The code is in this
// response only; a replay with the same Idempotency-Key returns it again
// from the stored response, kept in the Household's scope.
func (h *InvitationHandler) CreateInvitation(ctx context.Context, params oas.CreateInvitationParams) (oas.CreateInvitationRes, error) {
	issued, err := h.invitations.Issue(ctx, params.HouseholdID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.CreateInvitationNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("create invitation: %w", err)
	}

	return &oas.IssuedInvitation{InvitationID: issued.ID, Code: issued.Code, ExpiresAt: issued.ExpiresAt}, nil
}

// ListInvitations implements listInvitations.
func (h *InvitationHandler) ListInvitations(ctx context.Context, params oas.ListInvitationsParams) (oas.ListInvitationsRes, error) {
	list, err := h.invitations.ListOpen(ctx, params.HouseholdID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.ListInvitationsNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("list invitations: %w", err)
	}

	return invitationListResponse(list), nil
}

func invitationListResponse(list []app.OpenInvitation) *oas.InvitationList {
	items := make([]oas.Invitation, 0, len(list))
	for _, inv := range list {
		items = append(items, oas.Invitation{
			InvitationID: inv.ID,
			IssuedBy:     userRefResponse(inv.IssuedBy),
			IssuedAt:     inv.IssuedAt,
			ExpiresAt:    inv.ExpiresAt,
		})
	}

	return &oas.InvitationList{Items: items}
}

// CreateRealmInvitation implements createRealmInvitation. The code is in
// this response only; a replay with the same Idempotency-Key returns it
// again from the stored response.
func (h *InvitationHandler) CreateRealmInvitation(ctx context.Context, _ oas.CreateRealmInvitationParams,
) (oas.CreateRealmInvitationRes, error) {
	issued, err := h.invitations.IssueToRealm(ctx)

	switch {
	case realmNotVisible(err):
		return new(oas.CreateRealmInvitationNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrOperatorRequired):
		return new(oas.CreateRealmInvitationForbidden(operatorRequired())), nil
	case err != nil:
		return nil, fmt.Errorf("create realm invitation: %w", err)
	}

	return &oas.IssuedInvitation{InvitationID: issued.ID, Code: issued.Code, ExpiresAt: issued.ExpiresAt}, nil
}

// ListRealmInvitations implements listRealmInvitations.
func (h *InvitationHandler) ListRealmInvitations(ctx context.Context, _ oas.ListRealmInvitationsParams,
) (oas.ListRealmInvitationsRes, error) {
	list, err := h.invitations.ListOpenToRealm(ctx)

	switch {
	case realmNotVisible(err):
		return new(oas.ListRealmInvitationsNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrOperatorRequired):
		return new(oas.ListRealmInvitationsForbidden(operatorRequired())), nil
	case err != nil:
		return nil, fmt.Errorf("list realm invitations: %w", err)
	}

	return invitationListResponse(list), nil
}

// RevokeRealmInvitation implements revokeRealmInvitation. An Invitation
// that isn't open gets 404.
func (h *InvitationHandler) RevokeRealmInvitation(ctx context.Context, params oas.RevokeRealmInvitationParams,
) (oas.RevokeRealmInvitationRes, error) {
	err := h.invitations.RevokeToRealm(ctx, params.InvitationID)

	switch {
	case realmNotVisible(err), errors.Is(err, app.ErrInvitationNotFound):
		return new(oas.RevokeRealmInvitationNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrOperatorRequired):
		return new(oas.RevokeRealmInvitationForbidden(operatorRequired())), nil
	case err != nil:
		return nil, fmt.Errorf("revoke realm invitation: %w", err)
	}

	return &oas.RevokeRealmInvitationNoContent{}, nil
}

// RevokeInvitation implements revokeInvitation. An Invitation that isn't
// open, or a caller who isn't a member, gets 404.
func (h *InvitationHandler) RevokeInvitation(ctx context.Context, params oas.RevokeInvitationParams) (oas.RevokeInvitationRes, error) {
	err := h.invitations.Revoke(ctx, params.HouseholdID, params.InvitationID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrInvitationNotFound):
		return new(oas.RevokeInvitationNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("revoke invitation: %w", err)
	}

	return &oas.RevokeInvitationNoContent{}, nil
}

// userRefResponse leaves display_name out for a User who has none.
func userRefResponse(u app.UserRef) oas.UserRef {
	ref := oas.UserRef{UserID: u.ID}
	if u.DisplayName != "" {
		ref.DisplayName = oas.NewOptDisplayNameOut(oas.DisplayNameOut(u.DisplayName))
	}

	return ref
}
