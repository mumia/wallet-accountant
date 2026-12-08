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

// OperatorRequiredType is for a User admitted to a Realm who calls one of
// its Operator-only operations without being one of its Operators.
const OperatorRequiredType = "/problems/operator-required"

// operatorRequired is the 403 of every Operator-only operation, for
// app.ErrOperatorRequired.
func operatorRequired() oas.Problem {
	return httpapi.Problem(http.StatusForbidden, OperatorRequiredType, "Operator required",
		"Only an Operator of the Realm may do this.")
}

// realmNotVisible reports whether err means the caller may not know the
// Realm exists: they aren't admitted to it, or to any Realm. Every
// operation under /realms/{realm_id} answers both with 404 (ADR-0030).
func realmNotVisible(err error) bool {
	return errors.Is(err, app.ErrRealmNotFound) || errors.Is(err, app.ErrRegistrationRequired)
}

// ListRealms implements listRealms.
func (h *Handler) ListRealms(ctx context.Context) (oas.ListRealmsRes, error) {
	id, ok := authn.IdentityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}

	realms, err := h.realms.List(ctx, id)

	switch {
	case errors.Is(err, app.ErrRegistrationRequired):
		return new(oas.ListRealmsForbidden(registrationRequired())), nil
	case err != nil:
		return nil, fmt.Errorf("list realms: %w", err)
	}

	items := make([]oas.Realm, 0, len(realms))
	for _, r := range realms {
		items = append(items, *realmResponse(r))
	}

	return &oas.RealmList{Items: items}, nil
}

// GetRealm implements getRealm.
func (h *Handler) GetRealm(ctx context.Context, _ oas.GetRealmParams) (oas.GetRealmRes, error) {
	id, ok := authn.IdentityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}

	realm, err := h.realms.Get(ctx, id)

	switch {
	case realmNotVisible(err):
		return new(oas.GetRealmNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("get realm: %w", err)
	}

	return realmResponse(realm), nil
}

// ChangeRealm implements changeRealm.
func (h *Handler) ChangeRealm(ctx context.Context, req *oas.RealmChange, _ oas.ChangeRealmParams,
) (oas.ChangeRealmRes, error) {
	id, ok := authn.IdentityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}

	realm, err := h.realms.Rename(ctx, id, string(req.Name))

	switch {
	case realmNotVisible(err):
		return new(oas.ChangeRealmNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrOperatorRequired):
		return new(oas.ChangeRealmForbidden(operatorRequired())), nil
	case errors.Is(err, app.ErrInvalidRealm):
		return new(oas.ChangeRealmUnprocessableEntity(blankRealmName())), nil
	case err != nil:
		return nil, fmt.Errorf("change realm: %w", err)
	}

	return realmResponse(realm), nil
}

func realmResponse(r app.Realm) *oas.Realm {
	return &oas.Realm{ID: r.ID, Name: r.Name, IsOperator: r.IsOperator}
}
