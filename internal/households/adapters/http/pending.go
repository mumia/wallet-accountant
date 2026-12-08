package http

import (
	"context"

	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// The operations below are in the contract but not implemented yet: each
// answers 501 until its ticket in .scratch/realms lands.

// RevokeAdmission implements revokeAdmission (ticket 06).
func (h *Handler) RevokeAdmission(context.Context, oas.RevokeAdmissionParams) (oas.RevokeAdmissionRes, error) {
	return nil, httpapi.ErrNotImplemented
}
