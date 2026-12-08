package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/planning/app"
	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// Problem types for a Scheduled transaction command that is refused.
const (
	// InvalidScheduledTransactionType is for a Scheduled transaction
	// command the domain refuses; its reason says why.
	InvalidScheduledTransactionType = "/problems/invalid-scheduled-transaction"
	// InvalidAccountType is for an Account that isn't the Household's.
	InvalidAccountType = "/problems/invalid-account"
	// ScheduledTransactionSettledType is for deleting a Scheduled
	// transaction one of whose Occurrences was ever Matched or Skipped.
	ScheduledTransactionSettledType = "/problems/scheduled-transaction-settled"
)

// scheduledDetails explains each reason a Scheduled transaction is refused.
var scheduledDetails = map[domain.ScheduledRefusal]string{
	domain.ScheduledBlankName:  "A Scheduled transaction's name can't be blank.",
	domain.ScheduledZeroAmount: "A Scheduled transaction expects a non-zero amount.",
	domain.ScheduledInvalidAmount: "The amount must be in the Account's currency, " +
		"with no more than its decimal places.",
	domain.ScheduledInvalidTolerance: "The tolerance can't be below zero, and must be in the Account's currency " +
		"with no more than its decimal places.",
	domain.ScheduledNoCategoryOrTransfer: "A Scheduled transaction names a category_id, or a counterpart_account_id " +
		"for a Scheduled Transfer.",
	domain.ScheduledCategoryAndTransfer: "A Scheduled transaction names a category_id or a counterpart_account_id, " +
		"not both.",
	domain.ScheduledDirectionMismatch: "An Income Category expects money in (a positive amount), " +
		"an Expense Category money out (a negative one).",
	domain.ScheduledInvalidRecurrence: "The recurrence isn't valid: an unknown kind, an interval out of 1–99 or " +
		"given to a kind that doesn't take it, a day_of_month out of 1–31 or not MONTHLY, " +
		"or a change from before the start date.",
	domain.ScheduledEndBeforeStart: "The end date can't be before the start date.",
	domain.ScheduledEndAndCount:    "Give an end_date or a number of occurrences, not both.",
	domain.ScheduledSettledOccurrence: "An Occurrence on or after that date was Matched or Skipped: " +
		"change or end the Scheduled transaction after it.",
	domain.ScheduledUnknownAccount:          "The counterpart_account_id isn't one of the Household's Accounts.",
	domain.ScheduledSameAccount:             "A Scheduled Transfer moves money between two different Accounts.",
	domain.ScheduledCurrencyMismatch:        "Both Accounts of a Scheduled Transfer must have the same currency.",
	domain.ScheduledAccountKindNotSupported: "Loan and crypto wallet Accounts can't be in a Scheduled Transfer yet.",
}

// ScheduledHandler implements the Scheduled transaction operations of
// oas.Handler.
type ScheduledHandler struct {
	scheduled *app.ScheduledTransactions
}

// NewScheduledHandler returns the Scheduled transaction operations of the
// Planning HTTP adapter.
func NewScheduledHandler(scheduled *app.ScheduledTransactions) *ScheduledHandler {
	return &ScheduledHandler{scheduled: scheduled}
}

// ListScheduledTransactions implements listScheduledTransactions.
func (h *ScheduledHandler) ListScheduledTransactions(ctx context.Context, params oas.ListScheduledTransactionsParams,
) (oas.ListScheduledTransactionsRes, error) {
	var after *app.ScheduledCursor

	if c, ok := params.Cursor.Get(); ok {
		cursor, err := app.ParseScheduledCursor(c)
		if err != nil {
			p := httpapi.Problem(http.StatusBadRequest, InvalidCursorType, "Invalid cursor",
				"The cursor is not one this API handed out.")

			return new(oas.ListScheduledTransactionsBadRequest(p)), nil
		}

		after = &cursor
	}

	var account *uuid.UUID
	if a, ok := params.AccountID.Get(); ok {
		account = &a
	}

	page, err := h.scheduled.List(ctx, params.HouseholdID, account, after, int(params.Limit.Or(DefaultPageSize)))

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.ListScheduledTransactionsNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("list scheduled transactions: %w", err)
	}

	out := &oas.ScheduledTransactionPage{Items: make([]oas.ScheduledTransaction, 0, len(page.Items))}

	for _, st := range page.Items {
		out.Items = append(out.Items, *scheduledOut(st))
	}

	if page.Next != nil {
		out.NextCursor = oas.NewOptString(page.Next.String())
	}

	return out, nil
}

// GetScheduledTransaction implements getScheduledTransaction.
func (h *ScheduledHandler) GetScheduledTransaction(ctx context.Context, params oas.GetScheduledTransactionParams,
) (oas.GetScheduledTransactionRes, error) {
	st, err := h.scheduled.Get(ctx, params.HouseholdID, params.ScheduledTransactionID)

	switch {
	case notFound(err):
		return new(oas.GetScheduledTransactionNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("get scheduled transaction: %w", err)
	}

	return scheduledOut(st), nil
}

// CreateScheduledTransaction implements createScheduledTransaction.
func (h *ScheduledHandler) CreateScheduledTransaction(ctx context.Context, req *oas.ScheduledTransactionCreation,
	params oas.CreateScheduledTransactionParams,
) (oas.CreateScheduledTransactionRes, error) {
	in := app.NewScheduledTransaction{
		Name: string(req.Name), AccountID: req.AccountID,
		Term: termIn(req.StartDate, req.Amount, req.Tolerance, req.CategoryID, req.CounterpartAccountID, req.Party,
			req.Recurrence),
	}

	if end, ok := req.EndDate.Get(); ok {
		in.End = &end
	}

	if n, ok := req.Occurrences.Get(); ok {
		in.Occurrences = new(int(n))
	}

	if w, ok := req.MatchingWindowDays.Get(); ok {
		in.MatchingWindowDays = new(int(w))
	}

	st, err := h.scheduled.Create(ctx, params.HouseholdID, in)
	if errors.Is(err, app.ErrHouseholdNotFound) {
		return new(oas.CreateScheduledTransactionNotFound(httpapi.NotFoundProblem())), nil
	}

	if bad := badScheduled(err); bad != "" {
		return new(oas.CreateScheduledTransactionBadRequest(httpapi.Problem(http.StatusBadRequest, "", "", bad))), nil
	}

	if refused := scheduledRefused(err); refused != nil {
		return refused, nil
	}

	if err != nil {
		return nil, fmt.Errorf("create scheduled transaction: %w", err)
	}

	return scheduledOut(st), nil
}

// ChangeScheduledTransaction implements changeScheduledTransaction.
func (h *ScheduledHandler) ChangeScheduledTransaction(ctx context.Context, req *oas.ScheduledTransactionChange,
	params oas.ChangeScheduledTransactionParams,
) (oas.ChangeScheduledTransactionRes, error) {
	st, err := h.scheduled.Change(ctx, params.HouseholdID, params.ScheduledTransactionID,
		termIn(req.FromDate, req.Amount, req.Tolerance, req.CategoryID, req.CounterpartAccountID, req.Party,
			req.Recurrence))
	if notFound(err) {
		return new(oas.ChangeScheduledTransactionNotFound(httpapi.NotFoundProblem())), nil
	}

	if bad := badScheduled(err); bad != "" {
		return new(oas.ChangeScheduledTransactionBadRequest(httpapi.Problem(http.StatusBadRequest, "", "", bad))), nil
	}

	if refused := scheduledRefused(err); refused != nil {
		return refused, nil
	}

	if err != nil {
		return nil, fmt.Errorf("change scheduled transaction: %w", err)
	}

	return scheduledOut(st), nil
}

// UpdateScheduledTransaction implements updateScheduledTransaction.
func (h *ScheduledHandler) UpdateScheduledTransaction(ctx context.Context, req *oas.ScheduledTransactionUpdate,
	params oas.UpdateScheduledTransactionParams,
) (oas.UpdateScheduledTransactionRes, error) {
	var in app.ScheduledTransactionUpdate

	if name, ok := req.Name.Get(); ok {
		in.Name = new(string(name))
	}

	if w, ok := req.MatchingWindowDays.Get(); ok {
		in.MatchingWindowDays = new(int(w))
	}

	if req.EndDate.IsSet() {
		in.SetEnd = true

		if end, ok := req.EndDate.Get(); ok {
			in.End = &end
		}
	}

	st, err := h.scheduled.Update(ctx, params.HouseholdID, params.ScheduledTransactionID, in)
	if notFound(err) {
		return new(oas.UpdateScheduledTransactionNotFound(httpapi.NotFoundProblem())), nil
	}

	if bad := badScheduled(err); bad != "" {
		return new(oas.UpdateScheduledTransactionBadRequest(httpapi.Problem(http.StatusBadRequest, "", "", bad))), nil
	}

	if refused := scheduledRefused(err); refused != nil {
		return refused, nil
	}

	if err != nil {
		return nil, fmt.Errorf("update scheduled transaction: %w", err)
	}

	return scheduledOut(st), nil
}

// DeleteScheduledTransaction implements deleteScheduledTransaction.
func (h *ScheduledHandler) DeleteScheduledTransaction(ctx context.Context, params oas.DeleteScheduledTransactionParams,
) (oas.DeleteScheduledTransactionRes, error) {
	err := h.scheduled.Delete(ctx, params.HouseholdID, params.ScheduledTransactionID)

	switch {
	case notFound(err):
		return new(oas.DeleteScheduledTransactionNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, domain.ErrScheduledTransactionSettled):
		return new(oas.DeleteScheduledTransactionConflict(httpapi.Problem(http.StatusConflict,
			ScheduledTransactionSettledType, "Scheduled transaction settled",
			"One of its Occurrences was Matched or Skipped, so it can't be deleted: set its end date instead."))), nil
	case err != nil:
		return nil, fmt.Errorf("delete scheduled transaction: %w", err)
	}

	return &oas.DeleteScheduledTransactionNoContent{}, nil
}

// ListScheduledTransactionOccurrences implements
// listScheduledTransactionOccurrences.
func (h *ScheduledHandler) ListScheduledTransactionOccurrences(ctx context.Context,
	params oas.ListScheduledTransactionOccurrencesParams,
) (oas.ListScheduledTransactionOccurrencesRes, error) {
	list, err := h.scheduled.Occurrences(ctx, params.HouseholdID, params.ScheduledTransactionID, params.From,
		params.Until)

	switch {
	case notFound(err):
		return new(oas.ListScheduledTransactionOccurrencesNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrInvalidOccurrenceRange):
		return new(oas.ListScheduledTransactionOccurrencesBadRequest(httpapi.Problem(http.StatusBadRequest, "", "",
			"until can't be before from, nor more than 24 months after it."))), nil
	case err != nil:
		return nil, fmt.Errorf("list occurrences: %w", err)
	}

	out := &oas.OccurrenceList{Items: make([]oas.Occurrence, 0, len(list))}
	for _, o := range list {
		out.Items = append(out.Items, occurrenceOut(o))
	}

	return out, nil
}

// notFound reports whether err means the Household or the Scheduled
// transaction isn't one the caller may know.
func notFound(err error) bool {
	return errors.Is(err, app.ErrHouseholdNotFound) || errors.Is(err, domain.ErrScheduledTransactionNotFound)
}

// badScheduled is the detail of a 400 for a request the contract's limits
// should have stopped; empty for any other error.
func badScheduled(err error) string {
	switch {
	case errors.Is(err, domain.ErrInvalidMatchingWindow):
		return "matching_window_days must be between 0 and 31."
	case errors.Is(err, domain.ErrInvalidOccurrences):
		return "occurrences must be between 1 and 999."
	default:
		return ""
	}
}

// scheduledRefused is the 422 for a refused Scheduled transaction, Account
// or Category, as a ScheduledTransactionProblem; nil for any other error.
func scheduledRefused(err error) *oas.ScheduledTransactionProblem {
	problem := func(typ, title, detail string) *oas.ScheduledTransactionProblem {
		p := httpapi.Problem(http.StatusUnprocessableEntity, typ, title, detail)

		return &oas.ScheduledTransactionProblem{Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail}
	}

	if invalid, ok := errors.AsType[*domain.InvalidScheduledTransactionError](err); ok {
		out := problem(InvalidScheduledTransactionType, "Invalid Scheduled transaction", scheduledDetails[invalid.Reason])
		out.Reason = oas.NewOptString(string(invalid.Reason))

		return out
	}

	switch {
	case errors.Is(err, app.ErrAccountNotFound):
		return problem(InvalidAccountType, "Invalid Account", "The account_id isn't one of the Household's Accounts.")
	case errors.Is(err, app.ErrInternalCategory):
		return problem(InternalCategoryType, "Internal Category",
			"Only an Income or Expense Category can be scheduled; Internal Categories belong to the system.")
	case errors.Is(err, app.ErrCategoryNotFound):
		return problem(InvalidCategoryType, "Invalid Category", "The category_id isn't one of the Household's Categories.")
	default:
		return nil
	}
}

// termIn is a term from the request's fields.
func termIn(from time.Time, amount oas.Money, tolerance oas.OptMoney, category, counterpart oas.OptUUID,
	party oas.OptScheduledParty, r oas.Recurrence,
) app.TermInput {
	out := app.TermInput{
		From:   from,
		Amount: domain.Money{Amount: amount.Amount.Value, Currency: string(amount.Currency)},
		Party:  string(party.Or("")),
		Recurrence: domain.Recurrence{
			Kind: domain.RecurrenceKind(r.Kind), Interval: int(r.Interval.Or(0)), DayOfMonth: int(r.DayOfMonth.Or(0)),
		},
	}

	if t, ok := tolerance.Get(); ok {
		out.Tolerance = &domain.Money{Amount: t.Amount.Value, Currency: string(t.Currency)}
	}

	if c, ok := category.Get(); ok {
		out.CategoryID = &c
	}

	if c, ok := counterpart.Get(); ok {
		out.CounterpartAccountID = &c
	}

	return out
}

func scheduledOut(st app.ScheduledTransaction) *oas.ScheduledTransaction {
	c := currencyOf(st.Currency)

	out := &oas.ScheduledTransaction{
		ScheduledTransactionID: st.ID, Name: oas.ScheduledTransactionName(st.Name), AccountID: st.AccountID,
		MatchingWindowDays: oas.MatchingWindowDays(st.MatchingWindowDays), //nolint:gosec // 0–31
		Terms:              make([]oas.ScheduledTerm, 0, len(st.Schedule.Terms)),
	}

	if st.Schedule.End != nil {
		out.EndDate = oas.NewOptDate(*st.Schedule.End)
	}

	if st.Next != nil {
		out.NextOccurrence = oas.NewOptDate(*st.Next)
	}

	for _, t := range st.Schedule.Terms {
		term := oas.ScheduledTerm{
			FromDate: t.From, Amount: moneyIn(t.Amount, c), Tolerance: moneyIn(t.Tolerance, c),
			Recurrence: recurrenceOut(t.Recurrence),
		}

		if t.CategoryID != nil {
			term.CategoryID = oas.NewOptUUID(*t.CategoryID)
		}

		if t.CounterpartAccountID != nil {
			term.CounterpartAccountID = oas.NewOptUUID(*t.CounterpartAccountID)
		}

		if t.Party != "" {
			term.Party = oas.NewOptScheduledParty(oas.ScheduledParty(t.Party))
		}

		out.Terms = append(out.Terms, term)
	}

	return out
}

func recurrenceOut(r domain.Recurrence) oas.Recurrence {
	out := oas.Recurrence{Kind: oas.RecurrenceKind(r.Kind)}

	if r.Interval != 0 {
		out.Interval = oas.NewOptInt32(int32(r.Interval)) //nolint:gosec // 1–99
	}

	if r.DayOfMonth != 0 {
		out.DayOfMonth = oas.NewOptInt32(int32(r.DayOfMonth)) //nolint:gosec // 1–31
	}

	return out
}

func occurrenceOut(o app.OccurrenceView) oas.Occurrence {
	c := currencyOf(o.Currency)

	out := oas.Occurrence{
		ScheduledTransactionID: o.ScheduledTransactionID, Name: oas.ScheduledTransactionName(o.Name),
		AccountID: o.AccountID, Date: o.Date, ExpectedAmount: moneyIn(o.Expected, c),
		Tolerance: moneyIn(o.Tolerance, c), State: oas.OccurrenceState(o.State),
	}

	if o.CounterpartAccountID != nil {
		out.CounterpartAccountID = oas.NewOptUUID(*o.CounterpartAccountID)
	}

	if o.TransactionID != nil {
		out.TransactionID = oas.NewOptUUID(*o.TransactionID)
	}

	if b := o.Suggestion; b != nil {
		out.Suggestion = oas.NewOptTransaction(transactionOut(*b))
	}

	return out
}

// transactionOut is a booked Transaction as the API writes it, as the
// Ledger's Transaction reads write it. A suggested one is Matched to no
// Occurrence, so it has no scheduled_match.
func transactionOut(b app.BookedTransaction) oas.Transaction {
	out := oas.Transaction{
		TransactionID: b.ID, AccountID: b.AccountID, Amount: moneyIn(b.Amount, currencyOf(b.Currency)),
		BookingDate: b.BookingDate, TransactionDate: b.TransactionDate, Description: b.Description,
		CategoryID: b.CategoryID, CategoryName: b.CategoryName,
	}

	if !b.ValueDate.IsZero() {
		out.ValueDate = oas.NewOptDate(b.ValueDate)
	}

	if b.Party != "" {
		out.Party = oas.NewOptString(b.Party)
	}

	if b.ImportedTransactionID != uuid.Nil {
		out.ImportedTransactionID = oas.NewOptUUID(b.ImportedTransactionID)
	}

	if b.CounterpartAccountID != uuid.Nil {
		out.CounterpartAccountID = oas.NewOptUUID(b.CounterpartAccountID)
	}

	if b.MatchID != uuid.Nil {
		out.MatchID = oas.NewOptUUID(b.MatchID)
		out.MatchInseparable = oas.NewOptBool(b.MatchInseparable)
	}

	if b.CreatedByTransfer {
		out.CreatedByTransfer = oas.NewOptBool(true)
	}

	return out
}

// optionalDate is nil when the date isn't given.
func optionalDate(d oas.OptDate) *time.Time {
	if v, ok := d.Get(); ok {
		return &v
	}

	return nil
}

// currencyOf is the Account's currency; its code is always one the Ledger
// knows, so a failure leaves amounts with no decimal places.
func currencyOf(code string) sharedkernel.Currency {
	c, err := sharedkernel.ParseCurrency(code)
	if err != nil {
		return sharedkernel.Currency{}
	}

	return c
}
