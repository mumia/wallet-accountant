package http

import (
	"context"
	"errors"
	"fmt"

	"github.com/mumia/wallet-accountant/internal/ledger/app"
	"github.com/mumia/wallet-accountant/internal/ledger/domain"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// Problem types of recording a cash Transaction.
const (
	// InvalidTransactionType is for a cash Transaction the Ledger refuses:
	// a zero amount, one in another currency or too precise, or a date
	// after today or before the start date.
	InvalidTransactionType = "/problems/invalid-transaction"
	// InvalidTransferType is for a Transfer the Ledger refuses; its reason
	// says why.
	InvalidTransferType = "/problems/invalid-transfer"
)

// TransferReasonCategoryAndTransfer is the reason of a Transfer sent with a
// Category too.
const TransferReasonCategoryAndTransfer = "CATEGORY_AND_TRANSFER"

// transferDetails explains each reason a Transfer is refused.
var transferDetails = map[app.TransferReason]string{
	app.TransferSameAccount:     "The counterpart is the Transaction's own Account.",
	app.TransferCurrencyMatch:   "The counterpart has another Account currency.",
	app.TransferUnknownAccount:  "The counterpart is not one of the Household's Accounts.",
	app.TransferNotAMatchingLeg: "The legs aren't the two sides of one Transfer.",
	app.TransferAccountKindNotSupported: "Loan and crypto wallet Accounts take no part in Transfers yet: only cash, " +
		"bank and credit card Accounts do.",
	app.TransferBeforeStartDate: "The date is before the counterpart cash Account's start date.",
	app.TransferNotATransferLeg: "The Transaction isn't a Transfer leg of this Household: a Transaction with a " +
		"Category, the Opening balance Transaction and a reversal aren't.",
	app.TransferLegNotInTransit: "The leg isn't In transit: it is Matched to another leg, or reversed.",
}

// transferRefused is the 422 of a refused Transfer. A leg before the
// counterpart's start date names that Account and both dates; a Match
// refused for one of its legs names that leg.
func transferRefused(e *app.TransferRefusedError) *oas.TransferProblem {
	detail := transferDetails[e.Reason]

	if d, ok := errors.AsType[*domain.StartDateError](e); ok {
		detail = fmt.Sprintf("The date, %s, is before the counterpart cash Account's start date, %s: it didn't exist "+
			"yet. Record the Transaction against a Category, or as a Transfer with a cash Account that started on or "+
			"before that date.", d.BookingDate.Format(domain.DateLayout), d.StartDate.Format(domain.DateLayout))
	}

	p := httpapi.Unprocessable(InvalidTransferType, "Invalid Transfer", detail)
	p.Reason = oas.NewOptString(string(e.Reason))

	if a, ok := errors.AsType[*app.AccountError](e); ok {
		p.AccountID = oas.NewOptUUID(a.Account)
	}

	if l, ok := errors.AsType[*app.LegError](e); ok {
		p.TransactionID = oas.NewOptUUID(l.Transaction)
	}

	return p
}

// RecordCashTransaction implements recordCashTransaction. For a cash ↔
// cash Transfer it answers with the leg on this Account, carrying the
// match_id that names the other.
func (h *TransactionHandler) RecordCashTransaction(ctx context.Context, req *oas.CashTransactionCreation,
	params oas.RecordCashTransactionParams,
) (oas.RecordCashTransactionRes, error) {
	if req.CategoryID.Set && req.CounterpartAccountID.Set {
		p := httpapi.Unprocessable(InvalidTransferType, "Invalid Transfer",
			"A Transfer leg is booked against Account transfer: send category_id or counterpart_account_id, not both.")
		p.Reason = oas.NewOptString(TransferReasonCategoryAndTransfer)

		return p, nil
	}

	c := app.CashTransaction{
		Account:     params.AccountID,
		Date:        req.Date,
		Amount:      req.Amount.Amount.Value,
		Currency:    string(req.Amount.Currency),
		Description: req.Description,
		Party:       req.Party.Or(""),
	}

	if id, ok := req.CategoryID.Get(); ok {
		c.Category = &id
	}

	if id, ok := req.CounterpartAccountID.Get(); ok {
		c.Counterpart = &id
	}

	d, err := h.transactions.RecordCash(ctx, params.HouseholdID, c)

	if refused, ok := errors.AsType[*app.TransferRefusedError](err); ok {
		return transferRefused(refused), nil
	}

	if p := categoryDirection(err, req.CategoryID.Value); p != nil {
		return p, nil
	}

	invalid := func(typ, title, detail string) (oas.RecordCashTransactionRes, error) {
		return httpapi.Unprocessable(typ, title, detail), nil
	}

	monthErr, _ := errors.AsType[*domain.MonthError](err)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrAccountNotFound):
		return new(oas.RecordCashTransactionNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrMonthClosed) && monthErr != nil:
		p := httpapi.MonthClosed(monthErr.Month, monthErr.OpenMonth)
		p.AccountID = oas.NewOptUUID(params.AccountID)

		// A cash ↔ cash Transfer can be refused by the counterpart.
		if a, ok := errors.AsType[*app.AccountError](err); ok {
			p.AccountID = oas.NewOptUUID(a.Account)
		}

		return p, nil
	case errors.Is(err, app.ErrNotACashAccount):
		return invalid(NotACashAccountType, "Not a cash Account",
			"Only a cash Account takes Transactions by hand: a statement Account takes them only from its statements.")
	case errors.Is(err, app.ErrZeroAmount):
		return invalid(InvalidTransactionType, "Invalid Transaction", "The amount must not be zero.")
	case errors.Is(err, app.ErrCurrencyMismatch):
		return invalid(InvalidTransactionType, "Invalid Transaction", "The amount must be in the Account currency.")
	case errors.Is(err, domain.ErrTooManyDecimalPlaces):
		return invalid(InvalidTransactionType, "Invalid Transaction",
			"The amount has more decimal places than the Account currency.")
	case errors.Is(err, app.ErrDateInTheFuture):
		return invalid(InvalidTransactionType, "Invalid Transaction",
			"The date is after today: planned money belongs to Planning.")
	case errors.Is(err, app.ErrBookedBeforeStartDate):
		return invalid(InvalidTransactionType, "Invalid Transaction", "The date is before the Account's start date.")
	case errors.Is(err, app.ErrInternalCategory):
		return invalid(InternalCategoryType, "Internal Category",
			"Internal Categories belong to the system: only Uncategorised can be chosen.")
	case errors.Is(err, app.ErrCategoryNotFound):
		return invalid(InvalidCategoryType, "Invalid Category", "The category_id is not one of the Household's Categories.")
	case err != nil:
		return nil, fmt.Errorf("record cash transaction: %w", err)
	}

	return transactionOut(d)
}
