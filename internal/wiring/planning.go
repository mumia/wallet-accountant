package wiring

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	householdspg "github.com/mumia/wallet-accountant/internal/households/adapters/postgres"
	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
	ingestionapp "github.com/mumia/wallet-accountant/internal/ingestion/app"
	ledgerpg "github.com/mumia/wallet-accountant/internal/ledger/adapters/postgres"
	ledgerapp "github.com/mumia/wallet-accountant/internal/ledger/app"
	ledgerdomain "github.com/mumia/wallet-accountant/internal/ledger/domain"
	planningpg "github.com/mumia/wallet-accountant/internal/planning/adapters/postgres"
	planningapp "github.com/mumia/wallet-accountant/internal/planning/app"
	planningdomain "github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/platform/forwarding"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// BudgetActuals is the consumer group of the handler that collects Budget
// actuals from the Ledger's Transaction events. Renaming it replays every
// event, which is also how its first start reads the whole history.
const BudgetActuals = "planning.budget-actuals"

// BudgetMerge is the consumer group of the handler that merges a moved
// root's Budget into its new root's.
const BudgetMerge = "planning.budget-merge"

// OccurrenceUnmatch is the consumer group of the handler that Unmatches the
// Occurrence a reversed Transaction was Matched to.
const OccurrenceUnmatch = "planning.occurrence-unmatch"

// planningLedger is Planning's Ledger port, served by the Ledger's
// application services. It translates between the two contexts' terms, so
// neither imports the other.
type planningLedger struct {
	categories   *ledgerapp.Categories
	accounts     *ledgerapp.Accounts
	transactions *ledgerapp.Transactions
}

var (
	_ planningapp.Ledger             = planningLedger{}
	_ planningapp.LedgerAccounts     = planningLedger{}
	_ planningapp.LedgerTransactions = planningLedger{}
)

// BookedTransactions implements planningapp.LedgerTransactions.
func (l planningLedger) BookedTransactions(ctx context.Context, tx *eventstore.Tx, accounts []uuid.UUID,
	from, to time.Time,
) ([]planningapp.BookedTransaction, error) {
	list, err := l.transactions.Booked(ctx, tx, accounts, from, to)
	if err != nil {
		return nil, err //nolint:wrapcheck // already wrapped by the Ledger
	}

	out := make([]planningapp.BookedTransaction, 0, len(list))

	for _, d := range list {
		out = append(out, planningapp.BookedTransaction{
			ID: d.ID, AccountID: d.AccountID, Amount: d.Amount, Currency: d.Currency, BookingDate: d.BookingDate,
			TransactionDate: d.TransactionDate, ValueDate: d.ValueDate, Description: d.Description, Party: d.Party,
			CategoryID: d.CategoryID, CategoryName: d.CategoryName, ImportedTransactionID: d.ImportedTransactionID,
			CounterpartAccountID: d.CounterpartAccountID, MatchID: d.MatchID, CreatedByTransfer: d.CreatedByTransfer,
			MatchInseparable: d.MatchInseparable,
		})
	}

	return out, nil
}

// ledgerPlanning is the Ledger's TransactionAnnotations port, served by
// Planning's occurrence_settlements: the Match badge on the Ledger's
// Transaction reads. It translates between the two contexts' terms, so
// neither imports the other.
type ledgerPlanning struct {
	matches *planningapp.OccurrenceMatches
}

var _ ledgerapp.TransactionAnnotations = ledgerPlanning{}

// ScheduledMatches implements ledgerapp.TransactionAnnotations.
func (p ledgerPlanning) ScheduledMatches(ctx context.Context, tx *eventstore.Tx, transactions []uuid.UUID,
) (map[uuid.UUID]ledgerapp.ScheduledMatch, error) {
	matches, err := p.matches.Of(ctx, tx, transactions)
	if err != nil {
		return nil, err //nolint:wrapcheck // already wrapped by Planning
	}

	out := make(map[uuid.UUID]ledgerapp.ScheduledMatch, len(matches))
	for id, m := range matches {
		out[id] = ledgerapp.ScheduledMatch{
			ScheduledTransactionID: m.ScheduledTransactionID, Name: m.Name, OccurrenceDate: m.Date,
		}
	}

	return out, nil
}

// planningAccountKinds are the Ledger's Account kinds in Planning's terms.
var planningAccountKinds = map[ledgerdomain.AccountKind]planningapp.AccountKind{
	ledgerdomain.AccountKindBankAccount:  planningapp.AccountBank,
	ledgerdomain.AccountKindCreditCard:   planningapp.AccountCreditCard,
	ledgerdomain.AccountKindLoan:         planningapp.AccountLoan,
	ledgerdomain.AccountKindCryptoWallet: planningapp.AccountCryptoWallet,
	ledgerdomain.AccountKindCash:         planningapp.AccountCash,
}

// Account implements planningapp.LedgerAccounts.
func (l planningLedger) Account(ctx context.Context, tx *eventstore.Tx, account uuid.UUID) (planningapp.Account, error) {
	a, err := l.accounts.AccountForImport(ctx, tx, account)
	if errors.Is(err, ledgerapp.ErrAccountNotFound) {
		return planningapp.Account{}, planningapp.ErrAccountNotFound
	}

	if err != nil {
		return planningapp.Account{}, err //nolint:wrapcheck // already wrapped by the Ledger
	}

	return planningAccount(a)
}

// Accounts implements planningapp.LedgerAccounts.
func (l planningLedger) Accounts(ctx context.Context, tx *eventstore.Tx) ([]planningapp.Account, error) {
	list, err := l.accounts.ListIn(ctx, tx)
	if err != nil {
		return nil, err //nolint:wrapcheck // already wrapped by the Ledger
	}

	out := make([]planningapp.Account, 0, len(list))

	for _, a := range list {
		account, err := planningAccount(a)
		if err != nil {
			return nil, err
		}

		out = append(out, account)
	}

	return out, nil
}

// planningAccount is the Ledger's Account in Planning's terms.
func planningAccount(a ledgerapp.Account) (planningapp.Account, error) {
	currency, err := sharedkernel.ParseCurrency(a.Currency)
	if err != nil {
		return planningapp.Account{}, fmt.Errorf("account %s: %w", a.ID, err)
	}

	return planningapp.Account{
		ID: a.ID, Kind: planningAccountKinds[a.Kind], Currency: currency, Balance: a.Balance,
	}, nil
}

// planningIngestion is Planning's Ingestion port, served by Ingestion's
// application services: the Forecast's pending note. It translates between
// the two contexts' terms, so neither imports the other.
type planningIngestion struct {
	imported *ingestionapp.ImportedTransactions
}

var _ planningapp.Ingestion = planningIngestion{}

// PendingRows implements planningapp.Ingestion.
func (i planningIngestion) PendingRows(ctx context.Context, tx *eventstore.Tx,
) (map[uuid.UUID]planningapp.PendingRows, error) {
	totals, err := i.imported.PendingTotals(ctx, tx)
	if err != nil {
		return nil, err //nolint:wrapcheck // already wrapped by Ingestion
	}

	out := make(map[uuid.UUID]planningapp.PendingRows, len(totals))
	for id, t := range totals {
		out[id] = planningapp.PendingRows{Count: t.Count, MoneyIn: t.MoneyIn, MoneyOut: t.MoneyOut}
	}

	return out, nil
}

// planningKinds are the Ledger's Category kinds in Planning's terms.
var planningKinds = map[ledgerdomain.Kind]planningapp.CategoryKind{
	ledgerdomain.KindIncome:   planningapp.CategoryIncome,
	ledgerdomain.KindExpense:  planningapp.CategoryExpense,
	ledgerdomain.KindInternal: planningapp.CategoryInternal,
}

// Categories implements planningapp.Ledger.
func (l planningLedger) Categories(ctx context.Context, tx *eventstore.Tx) ([]planningapp.Category, error) {
	list, err := l.categories.ListIn(ctx, tx)
	if err != nil {
		return nil, err //nolint:wrapcheck // already wrapped by the Ledger
	}

	out := make([]planningapp.Category, 0, len(list))

	for _, c := range list {
		category := planningapp.Category{ID: c.ID, ParentID: c.ParentID, Name: c.Name, Kind: planningKinds[c.Kind]}
		if c.InternalRole == ledgerdomain.RoleUncategorised {
			category.InternalRole = planningapp.RoleUncategorised
		}

		out = append(out, category)
	}

	return out, nil
}

// budgetActuals keeps Planning's Budget actuals from the Ledger's
// transaction.recorded and transaction.categoryset events (consistency map:
// the Budget actuals of every command that records or recategorises a
// Transaction, deferred). It translates between the two contexts' terms, so
// neither imports the other.
func budgetActuals() forwarding.Handler {
	actuals := planningapp.NewActuals(planningpg.Actuals{})

	return forwarding.Handler{
		Name: BudgetActuals,
		Handle: func(ctx context.Context, tx pgx.Tx, ev eventstore.CloudEvent) error {
			recorded, ok, err := ledgerapp.TransactionRecordedIn(ev)
			if err != nil {
				return err //nolint:wrapcheck // already wrapped by the Ledger
			}

			if ok {
				postings := make([]planningapp.CategoryPosting, 0, len(recorded.CategoryPostings))
				for _, p := range recorded.CategoryPostings {
					postings = append(postings, planningapp.CategoryPosting{
						CategoryID: p.CategoryID, Amount: p.Amount, Currency: p.Currency,
					})
				}

				return actuals.Recorded(ctx, eventstore.HandlerTx(tx, ev), planningapp.RecordedTransaction{
					TransactionID: recorded.TransactionID, ReversalOf: recorded.ReversalOf,
					Month: planningdomain.MonthOf(recorded.TransactionDate), Postings: postings,
				})
			}

			set, ok, err := ledgerapp.TransactionRecategorisedIn(ev)
			if err != nil || !ok {
				return err //nolint:wrapcheck // already wrapped by the Ledger
			}

			return actuals.Recategorised(ctx, eventstore.HandlerTx(tx, ev), planningapp.TransactionRecategorised{
				TransactionID: set.TransactionID, CategoryID: set.CategoryID, PreviousCategoryID: set.PreviousCategoryID,
			})
		},
	}
}

// budgetMerge merges a moved root's Budget into its new root's on the
// Ledger's category.moved event (consistency map: Move Category, deferred;
// ADR-0028). It translates between the two contexts' terms, so neither
// imports the other. The worker has no request to scope, so the Ledger and
// Households services are built for the handler's transaction only: they
// read the Category tree and the Household fold, and run nothing else.
func budgetMerge() forwarding.Handler {
	categories := ledgerapp.NewCategories(nil, ledgerapp.NewCategoryAggregate(ledgerpg.CategoryFolds{}),
		ledgerpg.CategoryReader{})
	households := householdsapp.NewHouseholds(nil,
		householdsapp.NewHouseholdAggregate(householdspg.HouseholdFolds{}),
		householdspg.Lookups{}, householdspg.RealmLookups{}, householdspg.HouseholdLookups{}, categories)
	merges := planningapp.NewBudgetMerges(planningLedger{categories: categories}, households,
		planningapp.NewBudgetAggregate(planningpg.BudgetFolds{}))

	return forwarding.Handler{
		Name: BudgetMerge,
		Handle: func(ctx context.Context, tx pgx.Tx, ev eventstore.CloudEvent) error {
			moved, ok, err := ledgerapp.CategoryMovedIn(ev)
			if err != nil || !ok {
				return err //nolint:wrapcheck // already wrapped by the Ledger
			}

			return merges.Moved(ctx, eventstore.HandlerTx(tx, ev), planningapp.CategoryMoved{
				CategoryID: moved.CategoryID, ParentID: moved.ParentID, At: moved.At,
			})
		},
	}
}

// occurrenceUnmatch Unmatches the Occurrence Matched to a Transaction the
// Ledger reversed, on its transaction.reversed event (consistency map:
// Reverse Transaction, deferred). For a Transfer, reversing either leg
// Unmatches only when it is the Matched leg. It translates between the two
// contexts' terms, so neither imports the other.
func occurrenceUnmatch() forwarding.Handler {
	reversals := planningapp.NewOccurrenceReversals(
		planningapp.NewScheduledTransactionAggregate(planningpg.ScheduledTransactionFolds{}),
		planningpg.ScheduledTransactionReader{})

	return forwarding.Handler{
		Name: OccurrenceUnmatch,
		Handle: func(ctx context.Context, tx pgx.Tx, ev eventstore.CloudEvent) error {
			reversed, ok, err := ledgerapp.TransactionReversedIn(ev)
			if err != nil || !ok {
				return err //nolint:wrapcheck // already wrapped by the Ledger
			}

			return reversals.Reversed(ctx, eventstore.HandlerTx(tx, ev), reversed.TransactionID)
		},
	}
}
