package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/ledger/app"
	"github.com/mumia/wallet-accountant/internal/ledger/domain"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// InvalidCursorType is the problem type for a page cursor the API didn't
// hand out.
const InvalidCursorType = "/problems/invalid-cursor"

// MatchInseparableType is the problem type of a Match whose legs can't be
// Unmatched: reversing either reverses the other.
const MatchInseparableType = "/problems/match-inseparable"

// DefaultPageSize is how many items a page holds when the request doesn't
// say.
const DefaultPageSize = 50

// TransactionHandler implements the Transaction operations of oas.Handler.
type TransactionHandler struct {
	transactions *app.Transactions
}

// NewTransactionHandler returns the Transaction operations of the Ledger
// HTTP adapter.
func NewTransactionHandler(transactions *app.Transactions) *TransactionHandler {
	return &TransactionHandler{transactions: transactions}
}

// ListAccountTransactions implements listAccountTransactions.
func (h *TransactionHandler) ListAccountTransactions(ctx context.Context, params oas.ListAccountTransactionsParams,
) (oas.ListAccountTransactionsRes, error) {
	filter := app.TransactionFilter{Limit: int(params.Limit.Or(DefaultPageSize)), InTransit: params.InTransit.Or(false)}

	if m, ok := params.BookingMonth.Get(); ok {
		// The contract's pattern already checked it.
		month, err := time.Parse(domain.MonthLayout, m)
		if err != nil {
			return new(oas.ListAccountTransactionsBadRequest(httpapi.Problem(http.StatusBadRequest, "", "",
				"The booking_month must be written YYYY-MM."))), nil
		}

		filter.Month = month
	}

	if c, ok := params.Cursor.Get(); ok {
		cursor, err := app.ParseTransactionCursor(c)
		if err != nil {
			return new(oas.ListAccountTransactionsBadRequest(httpapi.Problem(http.StatusBadRequest, InvalidCursorType,
				"Invalid cursor", "The cursor is not one this API handed out."))), nil
		}

		filter.After = &cursor
	}

	page, err := h.transactions.List(ctx, params.HouseholdID, params.AccountID, filter)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrAccountNotFound):
		return new(oas.ListAccountTransactionsNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("list account transactions: %w", err)
	}

	out := &oas.AccountTransactionPage{Items: make([]oas.AccountTransaction, 0, len(page.Items))}

	for _, t := range page.Items {
		amount, err := money(t.Amount, t.Currency)
		if err != nil {
			return nil, err
		}

		out.Items = append(out.Items, oas.AccountTransaction{
			TransactionID:   t.TransactionID,
			Amount:          amount,
			BookingDate:     t.BookingDate,
			TransactionDate: t.TransactionDate,
			Description:     t.Description,
			CategoryID:      t.CategoryID,
			CategoryName:    t.CategoryName,

			ReversalOfTransactionID: optionalID(t.ReversalOf),
			ReversedByTransactionID: optionalID(t.ReversedBy),
			ImportedTransactionID:   optionalID(t.ImportedTransactionID),

			CounterpartAccountID: optionalID(t.CounterpartAccountID),
			MatchID:              optionalID(t.MatchID),
			CreatedByTransfer:    optionalTrue(t.CreatedByTransfer),
			MatchInseparable:     matchInseparable(t.MatchID, t.MatchInseparable),
			ScheduledMatch:       scheduledMatch(t.ScheduledMatch),
		})
	}

	if page.Next != nil {
		out.NextCursor = oas.NewOptString(page.Next.String())
	}

	return out, nil
}

// GetMatch implements getMatch.
func (h *TransactionHandler) GetMatch(ctx context.Context, params oas.GetMatchParams) (oas.GetMatchRes, error) {
	m, err := h.transactions.Match(ctx, params.HouseholdID, params.MatchID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrMatchNotFound):
		return new(oas.GetMatchNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("get match: %w", err)
	}

	return matchBody(m), nil
}

// matchBody is a Match as the API shows it.
func matchBody(m app.MatchDetail) *oas.Match {
	out := &oas.Match{
		MatchID: m.ID, Kind: "ACCOUNT_TRANSFER", ConfirmedBy: m.ConfirmedBy, ConfirmedAt: m.ConfirmedAt,
		Legs: make([]oas.MatchLeg, 0, len(m.Legs)),
	}

	for _, l := range m.Legs {
		out.Legs = append(out.Legs, oas.MatchLeg{
			TransactionID: l.TransactionID, AccountID: l.AccountID, BookingDate: l.BookingDate,
		})
	}

	return out
}

// MatchTransferLegs implements matchTransferLegs: 201 with Location for a
// new Match, 200 for two legs already Matched to each other. The contract
// lists no 404, so a Household the caller isn't a member of leaves through
// the default response.
func (h *TransactionHandler) MatchTransferLegs(ctx context.Context, req *oas.TransferLegsMatching,
	params oas.MatchTransferLegsParams,
) (oas.MatchTransferLegsRes, error) {
	// The contract holds exactly two.
	ids := [2]uuid.UUID{req.TransactionIds[0], req.TransactionIds[1]}

	m, created, err := h.transactions.MatchTransferLegs(ctx, params.HouseholdID, ids)

	if refused, ok := errors.AsType[*app.TransferRefusedError](err); ok {
		return transferRefused(refused), nil
	}

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return nil, fmt.Errorf("match transfer legs: %w", httpapi.ErrNotFound)
	case err != nil:
		return nil, fmt.Errorf("match transfer legs: %w", err)
	case !created:
		return matchBody(m), nil
	}

	return &oas.MatchHeaders{
		Location: fmt.Sprintf("/realms/%s/households/%s/matches/%s", params.RealmID, params.HouseholdID, m.ID),
		Response: *matchBody(m),
	}, nil
}

// UnmatchTransferLegs implements unmatchTransferLegs: 204, 404 as
// getMatch, and 409 for inseparable legs.
func (h *TransactionHandler) UnmatchTransferLegs(ctx context.Context, params oas.UnmatchTransferLegsParams,
) (oas.UnmatchTransferLegsRes, error) {
	err := h.transactions.UnmatchTransferLegs(ctx, params.HouseholdID, params.MatchID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrMatchNotFound):
		return new(oas.UnmatchTransferLegsNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrMatchInseparable):
		return new(oas.UnmatchTransferLegsConflict(httpapi.Problem(http.StatusConflict, MatchInseparableType,
			"Match can't be removed", "Reversing either leg reverses the other: one is a cash leg recorded "+
				"by an Accept as Transfer, or both are on cash Accounts. Reverse a leg instead."))), nil
	case err != nil:
		return nil, fmt.Errorf("unmatch transfer legs: %w", err)
	}

	return &oas.UnmatchTransferLegsNoContent{}, nil
}

// optionalTrue leaves out false.
func optionalTrue(b bool) oas.OptBool {
	if !b {
		return oas.OptBool{}
	}

	return oas.NewOptBool(true)
}

// matchInseparable is match_inseparable: present exactly when the
// Transaction has a Match.
func matchInseparable(match uuid.UUID, inseparable bool) oas.OptBool {
	if match == uuid.Nil {
		return oas.OptBool{}
	}

	return oas.NewOptBool(inseparable)
}

// scheduledMatch is the Match badge; absent while the Transaction is
// Matched to no Occurrence.
func scheduledMatch(m *app.ScheduledMatch) oas.OptScheduledMatch {
	if m == nil {
		return oas.OptScheduledMatch{}
	}

	return oas.NewOptScheduledMatch(oas.ScheduledMatch{
		ScheduledTransactionID: m.ScheduledTransactionID, Name: oas.ScheduledTransactionName(m.Name),
		OccurrenceDate: m.OccurrenceDate,
	})
}
