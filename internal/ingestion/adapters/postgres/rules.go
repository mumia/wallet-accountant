package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mumia/wallet-accountant/internal/ingestion/app"
	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// RuleFolds stores Rule folds, which are also the rules read model. The
// conditions are kept as JSON. A name another of the Household's Rules has,
// ignoring case and accents, is refused with app.ErrRuleNameTaken.
type RuleFolds struct{}

var _ eventstore.FoldStore[domain.RuleState] = RuleFolds{}

const ruleColumns = `name, enabled, conditions, category_id, deleted, created_at, updated_at`

func scanRule(row pgx.Row, extra ...any) (domain.RuleState, error) {
	var (
		s          domain.RuleState
		conditions []byte
	)

	dest := append([]any{&s.Name, &s.Enabled, &conditions, &s.CategoryID, &s.Deleted, &s.CreatedAt, &s.UpdatedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		return domain.RuleState{}, err //nolint:wrapcheck // callers wrap it
	}

	if err := json.Unmarshal(conditions, &s.Conditions); err != nil {
		return domain.RuleState{}, fmt.Errorf("decode rule conditions: %w", err)
	}

	s.Created = true

	return s, nil
}

// Load implements eventstore.FoldStore.
func (RuleFolds) Load(ctx context.Context, tx *eventstore.Tx, id uuid.UUID) (eventstore.Fold[domain.RuleState], bool, error) {
	var f eventstore.Fold[domain.RuleState]

	s, err := scanRule(tx.QueryRow(ctx, `SELECT `+ruleColumns+`, version, schema_version
		FROM rules WHERE household_id = $1 AND id = $2`, tx.HouseholdID(), id), &f.Version, &f.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.RuleState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.RuleState]{}, false, fmt.Errorf("load rule: %w", err)
	}

	f.State = s

	return f, true, nil
}

// Save implements eventstore.FoldStore.
func (RuleFolds) Save(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, f eventstore.Fold[domain.RuleState], expected int64) error {
	s := f.State

	conditions, err := json.Marshal(s.Conditions)
	if err != nil {
		return fmt.Errorf("encode rule conditions: %w", err)
	}

	args := []any{
		tx.HouseholdID(), id, s.Name, domain.Normalise(s.Name), s.Enabled, conditions, s.CategoryID, s.Deleted,
		s.CreatedAt, s.UpdatedAt, f.Version, f.SchemaVersion,
	}
	q := `INSERT INTO rules (household_id, id, name, name_key, enabled, conditions, category_id, deleted,
	          created_at, updated_at, version, schema_version)
	      VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) ON CONFLICT (id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE rules SET name = $3, name_key = $4, enabled = $5, conditions = $6, category_id = $7, deleted = $8,
		         created_at = $9, updated_at = $10, version = $11, schema_version = $12
		     WHERE household_id = $1 AND id = $2 AND version = $13`
	}

	tag, err := tx.Exec(ctx, q, args...)

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "rules_name_idx" {
		return fmt.Errorf("%w: %q", app.ErrRuleNameTaken, s.Name)
	}

	if err != nil {
		return fmt.Errorf("save rule: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	return nil
}

// RuleReader implements app.RuleReader.
type RuleReader struct{}

var _ app.RuleReader = RuleReader{}

// Rules implements app.RuleReader.
func (RuleReader) Rules(ctx context.Context, tx *eventstore.Tx, after *app.RuleCursor, limit int) ([]app.Rule, error) {
	q := `SELECT ` + ruleColumns + `, id FROM rules WHERE household_id = $1 AND NOT deleted`
	args := []any{tx.HouseholdID(), limit}

	if after != nil {
		q += ` AND (name_key, id) > ($3, $4)`
		args = append(args, after.NameKey, after.ID)
	}

	return readRules(ctx, tx, q+` ORDER BY name_key, id LIMIT $2`, args...)
}

// EnabledRules implements app.RuleReader.
func (RuleReader) EnabledRules(ctx context.Context, tx *eventstore.Tx) ([]app.Rule, error) {
	return readRules(ctx, tx, `SELECT `+ruleColumns+`, id FROM rules
		WHERE household_id = $1 AND enabled AND NOT deleted ORDER BY id`, tx.HouseholdID())
}

func readRules(ctx context.Context, tx *eventstore.Tx, q string, args ...any) ([]app.Rule, error) {
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list rules: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Rule, error) {
		var id uuid.UUID

		s, err := scanRule(r, &id)

		return app.Rule{ID: id, RuleState: s}, err
	})
	if err != nil {
		return nil, fmt.Errorf("list rules: %w", err)
	}

	return list, nil
}
