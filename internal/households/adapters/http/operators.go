package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// ListAdmissions implements listAdmissions.
func (h *Handler) ListAdmissions(ctx context.Context, _ oas.ListAdmissionsParams) (oas.ListAdmissionsRes, error) {
	id, ok := authn.IdentityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}

	list, err := h.realms.Admissions(ctx, id)

	switch {
	case realmNotVisible(err):
		return new(oas.ListAdmissionsNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrOperatorRequired):
		return new(oas.ListAdmissionsForbidden(operatorRequired())), nil
	case err != nil:
		return nil, fmt.Errorf("list admissions: %w", err)
	}

	items := make([]oas.Admission, 0, len(list))
	for _, a := range list {
		ref := userRefResponse(a.User)
		items = append(items, oas.Admission{
			UserID: ref.UserID, DisplayName: ref.DisplayName, AdmittedAt: a.AdmittedAt, IsOperator: a.IsOperator,
		})
	}

	return &oas.AdmissionList{Items: items}, nil
}

// PromoteOperator implements promoteOperator.
func (h *Handler) PromoteOperator(ctx context.Context, params oas.PromoteOperatorParams) (oas.PromoteOperatorRes, error) {
	id, ok := authn.IdentityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}

	err := h.realms.Promote(ctx, id, params.UserID)

	switch {
	case realmNotVisible(err), errors.Is(err, app.ErrNotAdmitted):
		return new(oas.PromoteOperatorNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrOperatorRequired):
		return new(oas.PromoteOperatorForbidden(operatorRequired())), nil
	case err != nil:
		return nil, fmt.Errorf("promote operator: %w", err)
	}

	return &oas.PromoteOperatorNoContent{}, nil
}

// DemoteOperator implements demoteOperator.
func (h *Handler) DemoteOperator(ctx context.Context, params oas.DemoteOperatorParams) (oas.DemoteOperatorRes, error) {
	id, ok := authn.IdentityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}

	err := h.realms.Demote(ctx, id, params.UserID)

	switch {
	case realmNotVisible(err), errors.Is(err, app.ErrNotAnOperator):
		return new(oas.DemoteOperatorNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrOperatorRequired):
		return new(oas.DemoteOperatorForbidden(operatorRequired())), nil
	case errors.Is(err, app.ErrLastOperator):
		return new(oas.DemoteOperatorConflict(httpapi.Problem(http.StatusConflict, LastOperatorType,
			"Last Operator", "The Realm's last Operator can't be demoted: promote another first."))), nil
	case err != nil:
		return nil, fmt.Errorf("demote operator: %w", err)
	}

	return &oas.DemoteOperatorNoContent{}, nil
}

// LastOperatorType is for demoting the Realm's last Operator: a Realm
// always has one (ADR-0030).
const LastOperatorType = "/problems/last-operator"
