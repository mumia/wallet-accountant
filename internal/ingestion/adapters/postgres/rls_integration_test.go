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
// adapter adds (ADR-0014, spec "Testing Decisions").

func TestConnectionsAreIsolatedByRowLevelSecurity(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)

	databasetest.AssertHouseholdIsolation(t, urls, databasetest.HouseholdTable{
		Name: "connections",
		Insert: func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
			_, err := tx.Exec(ctx, `INSERT INTO connections (household_id, id, account_id, kind, csv_mapping,
				csv_mapping_version, version, schema_version)
				VALUES ($1, $2, $3, 'statement_file_import', '{"delimiter": ";"}', 1, 2, 1)`,
				household, uuid.New(), uuid.New())

			return err
		},
	})
}

func TestRulesAreIsolatedByRowLevelSecurity(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)

	databasetest.AssertHouseholdIsolation(t, urls, databasetest.HouseholdTable{
		Name: "rules",
		Insert: func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
			_, err := tx.Exec(ctx, `INSERT INTO rules (household_id, id, name, name_key, enabled, conditions,
				category_id, deleted, created_at, updated_at, version, schema_version)
				VALUES ($1, $2, 'Mercadona', 'mercadona', true, '{"party": {"operator": "CONTAINS", "value": "mercadona"}}',
				$3, false, now(), now(), 1, 1)`,
				household, uuid.New(), uuid.New())

			return err
		},
	})
}

func TestRuleApplicationsAreIsolatedByRowLevelSecurity(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)

	insertApplication := func(ctx context.Context, tx pgx.Tx, household, id uuid.UUID) error {
		_, err := tx.Exec(ctx, `INSERT INTO rule_applications (household_id, id, rule_id, applied_at, applied_by,
			item_count, undone, version, schema_version)
			VALUES ($1, $2, $3, now(), $4, 1, false, 1, 1)`, household, id, uuid.New(), uuid.New())

		return err
	}

	databasetest.AssertHouseholdIsolation(t, urls, databasetest.HouseholdTable{
		Name: "rule_applications",
		Insert: func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
			return insertApplication(ctx, tx, household, uuid.New())
		},
	})

	databasetest.AssertHouseholdIsolation(t, urls, databasetest.HouseholdTable{
		Name: "rule_application_items",
		Insert: func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
			id := uuid.New()
			if err := insertApplication(ctx, tx, household, id); err != nil {
				return err
			}

			_, err := tx.Exec(ctx, `INSERT INTO rule_application_items (household_id, rule_application_id, position,
				imported_transaction_id, transaction_id, previous_rule_ids, applied_category_id, outcome)
				VALUES ($1, $2, 0, $3, $4, '{}', $5, 'APPLIED')`, household, id, uuid.New(), uuid.New(), uuid.New())

			return err
		},
	})
}
