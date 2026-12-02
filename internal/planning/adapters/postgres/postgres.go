// Package postgres is the Planning PostgreSQL adapter: the Budget fold
// store, which is also the budgets read model, and the Budget actuals the
// deferred handler keeps. Every table is Household-scoped (ADR-0014).
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mumia/wallet-accountant/internal/planning/app"
	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// BudgetFolds stores Budget folds, which are also the budgets read model,
// by stream ID with their Category's. The plan is kept as JSON.
type BudgetFolds struct{}

var _ eventstore.FoldStore[domain.BudgetState] = BudgetFolds{}

// Load implements eventstore.FoldStore.
func (BudgetFolds) Load(ctx context.Context, tx *eventstore.Tx, stream uuid.UUID,
) (eventstore.Fold[domain.BudgetState], bool, error) {
	var (
		f    eventstore.Fold[domain.BudgetState]
		plan []byte
	)

	err := tx.QueryRow(ctx, `SELECT category_id, plan, version, schema_version FROM budgets
		WHERE household_id = $1 AND stream_id = $2`, tx.HouseholdID(), stream).
		Scan(&f.State.CategoryID, &plan, &f.Version, &f.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.BudgetState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.BudgetState]{}, false, fmt.Errorf("load budget: %w", err)
	}

	if err := json.Unmarshal(plan, &f.State.Plan); err != nil {
		return eventstore.Fold[domain.BudgetState]{}, false, fmt.Errorf("decode budget plan: %w", err)
	}

	return f, true, nil
}

// Save implements eventstore.FoldStore.
func (BudgetFolds) Save(ctx context.Context, tx *eventstore.Tx, stream uuid.UUID,
	f eventstore.Fold[domain.BudgetState], expected int64,
) error {
	plan, err := json.Marshal(f.State.Plan)
	if err != nil {
		return fmt.Errorf("encode budget plan: %w", err)
	}

	args := []any{tx.HouseholdID(), stream, f.State.CategoryID, plan, f.Version, f.SchemaVersion}
	q := `INSERT INTO budgets (household_id, stream_id, category_id, plan, version, schema_version)
	      VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (stream_id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE budgets SET category_id = $3, plan = $4, version = $5, schema_version = $6
		     WHERE household_id = $1 AND stream_id = $2 AND version = $7`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save budget: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	return nil
}

// BudgetReader implements app.BudgetReader.
type BudgetReader struct{}

var _ app.BudgetReader = BudgetReader{}

// Budgets implements app.BudgetReader.
func (BudgetReader) Budgets(ctx context.Context, tx *eventstore.Tx) ([]app.Budget, error) {
	rows, err := tx.Query(ctx, `SELECT category_id, plan FROM budgets
		WHERE household_id = $1 AND jsonb_array_length(plan -> 'changes') > 0`, tx.HouseholdID())
	if err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Budget, error) {
		var (
			b    app.Budget
			plan []byte
		)

		if err := r.Scan(&b.CategoryID, &plan); err != nil {
			return app.Budget{}, err //nolint:wrapcheck // wrapped below
		}

		return b, json.Unmarshal(plan, &b.Plan)
	})
	if err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}

	return list, nil
}

// Actuals implements app.ActualStore and app.ActualReader on
// budget_actual_postings.
type Actuals struct{}

var (
	_ app.ActualStore  = Actuals{}
	_ app.ActualReader = Actuals{}
)

// Add implements app.ActualStore.
func (Actuals) Add(ctx context.Context, tx *eventstore.Tx, rows []app.ActualPosting) error {
	for _, r := range rows {
		if _, err := tx.Exec(ctx, `INSERT INTO budget_actual_postings (household_id, transaction_id, posting,
				original_transaction_id, category_id, month, currency, amount)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric) ON CONFLICT DO NOTHING`,
			tx.HouseholdID(), r.TransactionID, r.Posting, r.Original, r.CategoryID, r.Month.Start(), r.Currency,
			r.Amount.String()); err != nil {
			return fmt.Errorf("add actual: %w", err)
		}
	}

	return nil
}

// Move implements app.ActualStore.
func (Actuals) Move(ctx context.Context, tx *eventstore.Tx, transaction, from, to uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE budget_actual_postings SET category_id = $4
		WHERE household_id = $1 AND transaction_id = $2 AND category_id = $3`,
		tx.HouseholdID(), transaction, from, to); err != nil {
		return fmt.Errorf("move actuals: %w", err)
	}

	return nil
}

// Sums implements app.ActualReader: each Transaction is netted with its
// reversal first, so a reversed Transaction is neither money in nor out.
func (Actuals) Sums(ctx context.Context, tx *eventstore.Tx, from, to domain.Month) ([]app.ActualSum, error) {
	rows, err := tx.Query(ctx, `
		WITH per_transaction AS (
			SELECT category_id, currency, sum(amount) AS net
			FROM budget_actual_postings
			WHERE household_id = $1 AND month BETWEEN $2 AND $3
			GROUP BY category_id, currency, original_transaction_id
		)
		SELECT category_id, currency, sum(net)::text,
			COALESCE(sum(net) FILTER (WHERE net > 0), 0)::text,
			COALESCE(sum(net) FILTER (WHERE net < 0), 0)::text,
			bool_or(net <> 0)
		FROM per_transaction
		GROUP BY category_id, currency`, tx.HouseholdID(), from.Start(), to.Start())
	if err != nil {
		return nil, fmt.Errorf("sum actuals: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.ActualSum, error) {
		var (
			s            app.ActualSum
			net, in, out string
		)

		if err := r.Scan(&s.CategoryID, &s.Currency, &net, &in, &out, &s.Active); err != nil {
			return app.ActualSum{}, err //nolint:wrapcheck // wrapped below
		}

		var err error

		for _, d := range []struct {
			text string
			to   *sharedkernel.Decimal
		}{{net, &s.Net}, {in, &s.MoneyIn}, {out, &s.MoneyOut}} {
			if *d.to, err = sharedkernel.ParseDecimal(d.text); err != nil {
				return app.ActualSum{}, err //nolint:wrapcheck // wrapped below
			}
		}

		return s, nil
	})
	if err != nil {
		return nil, fmt.Errorf("sum actuals: %w", err)
	}

	return list, nil
}
