//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mumia/wallet-accountant/internal/platform/database/databasetest"
)

// Row-level security alone, with no query filter, isolates every table this
// adapter adds (ADR-0014).

func TestBudgetsAreIsolatedByRowLevelSecurity(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)

	databasetest.AssertHouseholdIsolation(t, urls, databasetest.HouseholdTable{
		Name: "budgets",
		Insert: func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
			_, err := tx.Exec(ctx, `INSERT INTO budgets (household_id, stream_id, category_id, plan, version, schema_version)
				VALUES ($1, $2, $3, '{"changes": [{"from": "2027-01", "period": "MONTHLY", "amount": "1000"}]}', 1, 1)`,
				household, uuid.New(), uuid.New())

			return err
		},
	})
}

func TestBudgetActualsAreIsolatedByRowLevelSecurity(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)

	databasetest.AssertHouseholdIsolation(t, urls, databasetest.HouseholdTable{
		Name: "budget_actual_postings",
		Insert: func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
			id := uuid.New()
			_, err := tx.Exec(ctx, `INSERT INTO budget_actual_postings (household_id, transaction_id, posting,
				original_transaction_id, category_id, month, currency, amount)
				VALUES ($1, $2, 0, $2, $3, '2027-01-01', 'EUR', -12.50)`, household, id, uuid.New())

			return err
		},
	})
}

func TestScheduledTransactionsAreIsolatedByRowLevelSecurity(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)

	databasetest.AssertHouseholdIsolation(t, urls, databasetest.HouseholdTable{
		Name: "scheduled_transactions",
		Insert: func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
			_, err := tx.Exec(ctx, `INSERT INTO scheduled_transactions (household_id, stream_id, account_id, name,
				currency, schedule, matching_window_days, version, schema_version)
				VALUES ($1, $2, $3, 'Salary', 'EUR', '{"terms": []}', 5, 1, 1)`, household, uuid.New(), uuid.New())

			return err
		},
	})
}

func TestOccurrenceSettlementsAreIsolatedByRowLevelSecurity(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)

	databasetest.AssertHouseholdIsolation(t, urls, databasetest.HouseholdTable{
		Name: "occurrence_settlements",
		Insert: func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
			_, err := tx.Exec(ctx, `INSERT INTO occurrence_settlements (household_id, scheduled_transaction_id, date,
				kind, transaction_id)
				VALUES ($1, $2, '2027-02-25', 'MATCHED', $3)`, household, uuid.New(), uuid.New())

			return err
		},
	})
}
