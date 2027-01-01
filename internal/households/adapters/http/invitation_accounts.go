package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// Problem types of creating an account from an Invitation (ADR-0031).
const (
	// LoginNameTakenType is for an email that already has an account.
	LoginNameTakenType = "/problems/login-name-taken"
	// InvitationClaimedType is for an Invitation another account claimed.
	InvitationClaimedType = "/problems/invitation-claimed"
	// AccountCreationUnavailableType is for an instance that creates no
	// accounts.
	AccountCreationUnavailableType = "/problems/account-creation-unavailable"
	// IdentityProviderUnavailableType is for a failure of the OpenID
	// Connect provider.
	IdentityProviderUnavailableType = "/problems/identity-provider-unavailable"
)

// InvitationAccountHandler implements the operations of oas.Handler that
// need no token: looking up an Invitation code and creating an account from
// one.
type InvitationAccountHandler struct {
	accounts *app.InvitationAccounts
	logger   httpapi.Logger
}

// NewInvitationAccountHandler returns the InvitationAccounts HTTP adapter.
// logger records why the identity provider failed, which the response
// doesn't say.
func NewInvitationAccountHandler(accounts *app.InvitationAccounts, logger httpapi.Logger) *InvitationAccountHandler {
	return &InvitationAccountHandler{accounts: accounts, logger: logger}
}

// CreateInvitationLookup implements createInvitationLookup.
func (h *InvitationAccountHandler) CreateInvitationLookup(ctx context.Context, req *oas.InvitationLookupCreation,
) (oas.CreateInvitationLookupRes, error) {
	status, err := h.accounts.Lookup(ctx, string(req.Code))

	switch {
	case errors.Is(err, app.ErrInvalidInvitation):
		return new(invalidInvitation()), nil
	case errors.Is(err, app.ErrIdentityProviderUnavailable):
		// The operation has no 503 of its own: this is its default response.
		return nil, &oas.ProblemStatusCode{
			StatusCode: http.StatusServiceUnavailable, Response: h.identityProviderUnavailable(ctx, err),
		}
	case err != nil:
		return nil, fmt.Errorf("create invitation lookup: %w", err)
	}

	return &oas.InvitationLookup{
		State: claimState(status.State), AccountCreationAvailable: status.AccountCreationAvailable,
	}, nil
}

// CreateInvitationAccount implements createInvitationAccount.
func (h *InvitationAccountHandler) CreateInvitationAccount(ctx context.Context, req *oas.InvitationAccountCreation,
) (oas.CreateInvitationAccountRes, error) {
	err := h.accounts.Create(ctx, string(req.Code), req.Email, string(req.DisplayName))

	switch {
	case errors.Is(err, app.ErrInvalidInvitation):
		return new(oas.CreateInvitationAccountUnprocessableEntity(invalidInvitation())), nil
	case errors.Is(err, domain.ErrDisplayNameRequired):
		return new(oas.CreateInvitationAccountUnprocessableEntity(blankDisplayName())), nil
	case errors.Is(err, app.ErrLoginNameTaken):
		p := httpapi.Problem(http.StatusConflict, LoginNameTakenType, "Login name taken",
			"This email already has an account. Sign in with it and redeem the code, which is still unused.")

		return new(oas.CreateInvitationAccountConflict(p)), nil
	case errors.Is(err, domain.ErrInvitationAlreadyClaimed):
		p := httpapi.Problem(http.StatusConflict, InvitationClaimedType, "Invitation already claimed",
			"An account was already created from this Invitation. Sign in with it instead.")

		return new(oas.CreateInvitationAccountConflict(p)), nil
	case errors.Is(err, app.ErrAccountCreationUnavailable):
		p := httpapi.Problem(http.StatusConflict, AccountCreationUnavailableType, "Account creation unavailable",
			"Accounts can't be created here. Sign in with one you have and redeem the code.")

		return new(oas.CreateInvitationAccountConflict(p)), nil
	case errors.Is(err, app.ErrIdentityProviderUnavailable):
		return new(oas.CreateInvitationAccountServiceUnavailable(h.identityProviderUnavailable(ctx, err))), nil
	case err != nil:
		return nil, fmt.Errorf("create invitation account: %w", err)
	}

	return &oas.CreateInvitationAccountAccepted{}, nil
}

// identityProviderUnavailable is the 503 of a provider failure, which it
// logs. The port's errors never hold an email or a display name.
func (h *InvitationAccountHandler) identityProviderUnavailable(ctx context.Context, err error) oas.Problem {
	h.logger.ErrorContext(ctx, "identity provider failed", "error", err)

	return httpapi.Problem(http.StatusServiceUnavailable, IdentityProviderUnavailableType,
		"Identity provider unavailable", "The sign-in provider failed. Try the same request again.")
}

func claimState(s app.InvitationClaimState) string {
	switch s {
	case app.InvitationClaimedPending:
		return "CLAIMED_PENDING"
	case app.InvitationClaimedActive:
		return "CLAIMED_ACTIVE"
	case app.InvitationOpen:
	}

	return "OPEN"
}
