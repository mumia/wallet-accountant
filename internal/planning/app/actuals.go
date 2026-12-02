package app

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// CategoryPosting is a recorded Transaction's Posting on a Category, as the
// Ledger records it: Amount is what the Category receives, so money into
// the Account is negative here.
type CategoryPosting struct {
	CategoryID uuid.UUID
	Amount     sharedkernel.Decimal
	Currency   string
}

// RecordedTransaction is a Transaction the Ledger recorded, as Planning
// needs it: its month is its Transaction date's, and ReversalOf names the
// Transaction a reversal reverses (uuid.Nil otherwise).
type RecordedTransaction struct {
	TransactionID uuid.UUID
	ReversalOf    uuid.UUID
	Month         domain.Month
	Postings      []CategoryPosting
}

// TransactionRecategorised is a Transaction whose Category the Ledger
// changed from PreviousCategoryID to CategoryID.
type TransactionRecategorised struct {
	TransactionID      uuid.UUID
	CategoryID         uuid.UUID
	PreviousCategoryID uuid.UUID
}

// ActualPosting is one row of the actuals: a Category Posting of a
// Transaction in its Transaction-date month, with the amount as the Account
// sees it (positive is money in). Original is the Transaction a reversal
// reverses, or the Transaction itself, so a reversal and its original net
// out together.
type ActualPosting struct {
	TransactionID uuid.UUID
	Original      uuid.UUID
	Posting       int
	CategoryID    uuid.UUID
	Month         domain.Month
	Currency      string
	Amount        sharedkernel.Decimal
}

// ActualStore keeps the Household's actuals (budget_actual_postings).
type ActualStore interface {
	// Add stores the rows; a row stored before is left as it is.
	Add(ctx context.Context, tx *eventstore.Tx, rows []ActualPosting) error
	// Move moves the Transaction's rows on one Category to another.
	Move(ctx context.Context, tx *eventstore.Tx, transaction, from, to uuid.UUID) error
}

// ActualSum is the actuals of one Category in one currency over a period.
// Net is the sum, as the Account sees it. MoneyIn and MoneyOut add up the
// Transactions that net to money in and to money out, each with its
// reversal (MoneyOut is negative). Active says some Transaction didn't net
// out to zero.
type ActualSum struct {
	CategoryID uuid.UUID
	Currency   string
	Net        sharedkernel.Decimal
	MoneyIn    sharedkernel.Decimal
	MoneyOut   sharedkernel.Decimal
	Active     bool
}

// ActualReader reads the Household's actuals.
type ActualReader interface {
	// Sums returns the actuals of every Category and currency with rows in
	// the months from from to to, both included.
	Sums(ctx context.Context, tx *eventstore.Tx, from, to domain.Month) ([]ActualSum, error)
}

// Actuals collects Budget actuals from the Ledger's Transaction events
// (budgets spec "Actuals", ADR-0013). Its deferred handler runs it in the
// transaction it was given, set to the event's Household.
type Actuals struct {
	store ActualStore
}

// NewActuals returns the Actuals service.
func NewActuals(store ActualStore) *Actuals { return &Actuals{store: store} }

// Recorded stores one row per Posting on a Category, Internal ones
// included (they never count toward a Budget, but Uncategorised is shown).
func (a *Actuals) Recorded(ctx context.Context, tx *eventstore.Tx, t RecordedTransaction) error {
	original := t.TransactionID
	if t.ReversalOf != uuid.Nil {
		original = t.ReversalOf
	}

	rows := make([]ActualPosting, 0, len(t.Postings))
	for n, p := range t.Postings {
		rows = append(rows, ActualPosting{
			TransactionID: t.TransactionID, Original: original, Posting: n, CategoryID: p.CategoryID,
			Month: t.Month, Currency: p.Currency, Amount: p.Amount.Neg(),
		})
	}

	if err := a.store.Add(ctx, tx, rows); err != nil {
		return fmt.Errorf("record actuals of %s: %w", t.TransactionID, err)
	}

	return nil
}

// Recategorised moves the Transaction's rows to its new Category.
func (a *Actuals) Recategorised(ctx context.Context, tx *eventstore.Tx, r TransactionRecategorised) error {
	if err := a.store.Move(ctx, tx, r.TransactionID, r.PreviousCategoryID, r.CategoryID); err != nil {
		return fmt.Errorf("move actuals of %s: %w", r.TransactionID, err)
	}

	return nil
}
