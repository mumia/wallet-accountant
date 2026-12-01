package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mumia/wallet-accountant/internal/ingestion/app"
	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// RuleApplicationFolds stores Rule application folds, which are also the
// rule_applications and rule_application_items read models: one row for
// the application, and one per row it recategorised, in order.
type RuleApplicationFolds struct{}

var _ eventstore.FoldStore[domain.RuleApplicationState] = RuleApplicationFolds{}

const ruleApplicationColumns = `id, rule_id, applied_at, applied_by, item_count, undone, undone_at, undone_by`

func scanRuleApplication(row pgx.Row, extra ...any) (app.RuleApplication, error) {
	var (
		a        app.RuleApplication
		undoneAt *time.Time
		undoneBy *uuid.UUID
	)

	dest := append([]any{&a.ID, &a.RuleID, &a.AppliedAt, &a.AppliedBy, &a.Count, &a.Undone, &undoneAt, &undoneBy}, extra...)
	if err := row.Scan(dest...); err != nil {
		return app.RuleApplication{}, err //nolint:wrapcheck // callers wrap it
	}

	if undoneAt != nil {
		a.UndoneAt = *undoneAt
	}

	if undoneBy != nil {
		a.UndoneBy = *undoneBy
	}

	return a, nil
}

const ruleApplicationItemColumns = `position, imported_transaction_id, transaction_id, previous_category_id,
	COALESCE(previous_source, ''), previous_rule_ids, applied_category_id, outcome`

func scanRuleApplicationItem(row pgx.Row) (app.RuleApplicationItem, error) {
	var (
		i        app.RuleApplicationItem
		previous *uuid.UUID
		source   string
		outcome  string
	)

	if err := row.Scan(&i.Position, &i.ImportedTransactionID, &i.TransactionID, &previous, &source,
		&i.PreviousRuleIDs, &i.AppliedCategoryID, &outcome); err != nil {
		return app.RuleApplicationItem{}, err //nolint:wrapcheck // callers wrap it
	}

	if previous != nil {
		i.PreviousCategoryID = *previous
	}

	if len(i.PreviousRuleIDs) == 0 {
		i.PreviousRuleIDs = nil
	}

	i.PreviousSource, i.Outcome = domain.SourceKind(source), domain.RuleApplicationOutcome(outcome)

	return i, nil
}

// Load implements eventstore.FoldStore.
func (RuleApplicationFolds) Load(ctx context.Context, tx *eventstore.Tx, id uuid.UUID,
) (eventstore.Fold[domain.RuleApplicationState], bool, error) {
	var f eventstore.Fold[domain.RuleApplicationState]

	a, err := scanRuleApplication(tx.QueryRow(ctx, `SELECT `+ruleApplicationColumns+`, version, schema_version
		FROM rule_applications WHERE household_id = $1 AND id = $2`, tx.HouseholdID(), id), &f.Version, &f.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.RuleApplicationState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.RuleApplicationState]{}, false, fmt.Errorf("load rule application: %w", err)
	}

	items, err := readRuleApplicationItems(ctx, tx, `SELECT `+ruleApplicationItemColumns+` FROM rule_application_items
		WHERE household_id = $1 AND rule_application_id = $2 ORDER BY position`, tx.HouseholdID(), id)
	if err != nil {
		return eventstore.Fold[domain.RuleApplicationState]{}, false, err
	}

	f.State = domain.RuleApplicationState{
		Recorded: true, RuleID: a.RuleID, AppliedAt: a.AppliedAt, AppliedBy: a.AppliedBy, Undone: a.Undone,
		UndoneAt: a.UndoneAt, UndoneBy: a.UndoneBy,
		Items:    make([]domain.RuleApplicationItem, 0, len(items)),
		Outcomes: make([]domain.RuleApplicationOutcome, 0, len(items)),
	}

	for _, i := range items {
		f.State.Items = append(f.State.Items, i.RuleApplicationItem)
		f.State.Outcomes = append(f.State.Outcomes, i.Outcome)
	}

	return f, true, nil
}

// Save implements eventstore.FoldStore. Every item is written each time,
// so a rebuild agrees with the events.
func (RuleApplicationFolds) Save(ctx context.Context, tx *eventstore.Tx, id uuid.UUID,
	f eventstore.Fold[domain.RuleApplicationState], expected int64,
) error {
	s := f.State

	var (
		undoneAt *time.Time
		undoneBy *uuid.UUID
	)

	if s.Undone {
		undoneAt, undoneBy = &s.UndoneAt, &s.UndoneBy
	}

	args := []any{
		tx.HouseholdID(), id, s.RuleID, s.AppliedAt, s.AppliedBy, len(s.Items), s.Undone, undoneAt, undoneBy,
		f.Version, f.SchemaVersion,
	}
	q := `INSERT INTO rule_applications (household_id, id, rule_id, applied_at, applied_by, item_count, undone,
	          undone_at, undone_by, version, schema_version)
	      VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) ON CONFLICT (id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE rule_applications SET rule_id = $3, applied_at = $4, applied_by = $5, item_count = $6, undone = $7,
		         undone_at = $8, undone_by = $9, version = $10, schema_version = $11
		     WHERE household_id = $1 AND id = $2 AND version = $12`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save rule application: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	return saveRuleApplicationItems(ctx, tx, id, s)
}

// saveRuleApplicationItems writes every item of the Rule application, in
// one statement.
func saveRuleApplicationItems(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, s domain.RuleApplicationState) error {
	n := len(s.Items)
	positions := make([]int, n)
	imported := make([]uuid.UUID, n)
	transactions := make([]uuid.UUID, n)
	previous := make([]*uuid.UUID, n)
	sources := make([]*string, n)
	// Arrays of arrays must be rectangular in PostgreSQL, so the Rule IDs
	// go as text and are parsed back.
	ruleIDs := make([]string, n)
	applied := make([]uuid.UUID, n)
	outcomes := make([]string, n)

	for k, i := range s.Items {
		positions[k], imported[k], transactions[k], applied[k] = k, i.ImportedTransactionID, i.TransactionID,
			i.AppliedCategoryID

		if i.PreviousCategoryID != uuid.Nil {
			previous[k] = new(i.PreviousCategoryID)
		}

		if i.PreviousSource != "" {
			sources[k] = new(string(i.PreviousSource))
		}

		ruleIDs[k] = uuidArray(i.PreviousRuleIDs)
		outcomes[k] = string(domain.OutcomeApplied)

		if k < len(s.Outcomes) {
			outcomes[k] = string(s.Outcomes[k])
		}
	}

	_, err := tx.Exec(ctx, `INSERT INTO rule_application_items (household_id, rule_application_id, position,
	        imported_transaction_id, transaction_id, previous_category_id, previous_source, previous_rule_ids,
	        applied_category_id, outcome)
	    SELECT $1, $2, i.position, i.imported, i.transaction, i.previous, i.source, i.rule_ids::uuid[], i.applied,
	           i.outcome
	    FROM unnest($3::int[], $4::uuid[], $5::uuid[], $6::uuid[], $7::text[], $8::text[], $9::uuid[], $10::text[])
	         AS i(position, imported, transaction, previous, source, rule_ids, applied, outcome)
	    ON CONFLICT (rule_application_id, position) DO UPDATE SET
	        imported_transaction_id = EXCLUDED.imported_transaction_id, transaction_id = EXCLUDED.transaction_id,
	        previous_category_id = EXCLUDED.previous_category_id, previous_source = EXCLUDED.previous_source,
	        previous_rule_ids = EXCLUDED.previous_rule_ids, applied_category_id = EXCLUDED.applied_category_id,
	        outcome = EXCLUDED.outcome`,
		tx.HouseholdID(), id, positions, imported, transactions, previous, sources, ruleIDs, applied, outcomes)
	if err != nil {
		return fmt.Errorf("save rule application items: %w", err)
	}

	return nil
}

// uuidArray writes the IDs as a PostgreSQL array literal.
func uuidArray(ids []uuid.UUID) string {
	out := "{"

	for k, id := range ids {
		if k > 0 {
			out += ","
		}

		out += id.String()
	}

	return out + "}"
}

// RuleApplicationReader implements app.RuleApplicationReader.
type RuleApplicationReader struct{}

var _ app.RuleApplicationReader = RuleApplicationReader{}

// RuleApplications implements app.RuleApplicationReader.
func (RuleApplicationReader) RuleApplications(ctx context.Context, tx *eventstore.Tx, rule *uuid.UUID,
	after *app.RuleApplicationCursor, limit int,
) ([]app.RuleApplication, error) {
	var (
		afterAt *time.Time
		afterID *uuid.UUID
	)

	if after != nil {
		afterAt, afterID = &after.AppliedAt, &after.ID
	}

	rows, err := tx.Query(ctx, `SELECT `+ruleApplicationColumns+` FROM rule_applications
		WHERE household_id = $1 AND ($2::uuid IS NULL OR rule_id = $2)
		  AND ($3::timestamptz IS NULL OR (applied_at, id) < ($3, $4::uuid))
		ORDER BY applied_at DESC, id DESC
		LIMIT $5`, tx.HouseholdID(), rule, afterAt, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list rule applications: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.RuleApplication, error) {
		return scanRuleApplication(r)
	})
	if err != nil {
		return nil, fmt.Errorf("list rule applications: %w", err)
	}

	return list, nil
}

// RuleApplicationItems implements app.RuleApplicationReader.
func (RuleApplicationReader) RuleApplicationItems(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, after *int,
	limit int,
) ([]app.RuleApplicationItem, error) {
	return readRuleApplicationItems(ctx, tx, `SELECT `+ruleApplicationItemColumns+` FROM rule_application_items
		WHERE household_id = $1 AND rule_application_id = $2 AND ($3::int IS NULL OR position > $3)
		ORDER BY position LIMIT $4`, tx.HouseholdID(), id, after, limit)
}

func readRuleApplicationItems(ctx context.Context, tx *eventstore.Tx, q string, args ...any,
) ([]app.RuleApplicationItem, error) {
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list rule application items: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.RuleApplicationItem, error) {
		return scanRuleApplicationItem(r)
	})
	if err != nil {
		return nil, fmt.Errorf("list rule application items: %w", err)
	}

	return list, nil
}
