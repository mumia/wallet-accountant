package wiring

import (
	"context"

	"github.com/jackc/pgx/v5"

	ledgerapp "github.com/mumia/wallet-accountant/internal/ledger/app"
	ledgerdomain "github.com/mumia/wallet-accountant/internal/ledger/domain"
	planningpg "github.com/mumia/wallet-accountant/internal/planning/adapters/postgres"
	planningapp "github.com/mumia/wallet-accountant/internal/planning/app"
	planningdomain "github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/platform/forwarding"
)

// BudgetActuals is the consumer group of the handler that collects Budget
// actuals from the Ledger's Transaction events. Renaming it replays every
// event, which is also how its first start reads the whole history.
const BudgetActuals = "planning.budget-actuals"

// planningLedger is Planning's Ledger port, served by the Ledger's
// application services. It translates between the two contexts' terms, so
// neither imports the other.
type planningLedger struct {
	categories *ledgerapp.Categories
}

var _ planningapp.Ledger = planningLedger{}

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
