package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mumia/wallet-accountant/internal/planning/app"
	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// ScheduledTransactionFolds stores Scheduled transaction folds, which are
// also the scheduled_transactions read model. The schedule and the
// settlements are kept as JSON.
type ScheduledTransactionFolds struct{}

var _ eventstore.FoldStore[domain.ScheduledTransactionState] = ScheduledTransactionFolds{}

const scheduledColumns = `stream_id, account_id, name, currency, schedule, matching_window_days, settlements,
	ever_settled, deleted, version, schema_version`

// scanScheduled scans a row of scheduledColumns.
func scanScheduled(row pgx.Row) (uuid.UUID, eventstore.Fold[domain.ScheduledTransactionState], error) {
	var (
		id                    uuid.UUID
		f                     eventstore.Fold[domain.ScheduledTransactionState]
		schedule, settlements []byte
	)

	s := &f.State

	err := row.Scan(&id, &s.AccountID, &s.Name, &s.Currency, &schedule, &s.MatchingWindowDays, &settlements,
		&s.EverSettled, &s.Deleted, &f.Version, &f.SchemaVersion)
	if err != nil {
		return uuid.Nil, f, err //nolint:wrapcheck // wrapped by the callers
	}

	s.Created = true

	if err := json.Unmarshal(schedule, &s.Schedule); err != nil {
		return uuid.Nil, f, fmt.Errorf("decode schedule: %w", err)
	}

	if err := json.Unmarshal(settlements, &s.Settlements); err != nil {
		return uuid.Nil, f, fmt.Errorf("decode settlements: %w", err)
	}

	return id, f, nil
}

// Load implements eventstore.FoldStore.
func (ScheduledTransactionFolds) Load(ctx context.Context, tx *eventstore.Tx, stream uuid.UUID,
) (eventstore.Fold[domain.ScheduledTransactionState], bool, error) {
	_, f, err := scanScheduled(tx.QueryRow(ctx, `SELECT `+scheduledColumns+` FROM scheduled_transactions
		WHERE household_id = $1 AND stream_id = $2`, tx.HouseholdID(), stream))
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.ScheduledTransactionState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.ScheduledTransactionState]{}, false, fmt.Errorf("load scheduled transaction: %w", err)
	}

	return f, true, nil
}

// Save implements eventstore.FoldStore.
func (ScheduledTransactionFolds) Save(ctx context.Context, tx *eventstore.Tx, stream uuid.UUID,
	f eventstore.Fold[domain.ScheduledTransactionState], expected int64,
) error {
	s := f.State

	schedule, err := json.Marshal(s.Schedule)
	if err != nil {
		return fmt.Errorf("encode schedule: %w", err)
	}

	settled := s.Settlements
	if settled == nil {
		settled = []domain.Settlement{}
	}

	settlements, err := json.Marshal(settled)
	if err != nil {
		return fmt.Errorf("encode settlements: %w", err)
	}

	var counterpart *uuid.UUID
	if n := len(s.Schedule.Terms); n > 0 {
		counterpart = s.Schedule.Terms[n-1].CounterpartAccountID
	}

	args := []any{
		tx.HouseholdID(), stream, s.AccountID, counterpart, s.Name, s.Currency, schedule, s.MatchingWindowDays,
		settlements, s.EverSettled, s.Deleted, f.Version, f.SchemaVersion,
	}
	q := `INSERT INTO scheduled_transactions (household_id, stream_id, account_id, counterpart_account_id, name,
	          currency, schedule, matching_window_days, settlements, ever_settled, deleted, version, schema_version)
	      VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) ON CONFLICT (stream_id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE scheduled_transactions SET account_id = $3, counterpart_account_id = $4, name = $5, currency = $6,
		         schedule = $7, matching_window_days = $8, settlements = $9, ever_settled = $10, deleted = $11,
		         version = $12, schema_version = $13
		     WHERE household_id = $1 AND stream_id = $2 AND version = $14`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save scheduled transaction: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	return saveSettlements(ctx, tx, stream, s.Settlements)
}

// settlementsTransactionKey is the unique index that keeps a Transaction
// from Matching two Occurrences.
const settlementsTransactionKey = "occurrence_settlements_transaction_key"

// uniqueViolation is PostgreSQL's SQLSTATE for a unique violation.
const uniqueViolation = "23505"

// saveSettlements replaces the Scheduled transaction's rows in the
// occurrence_settlements read model. A Transaction already Matched to
// another Occurrence, by a confirm that committed meanwhile, is refused as
// TRANSACTION_ALREADY_MATCHED.
func saveSettlements(ctx context.Context, tx *eventstore.Tx, stream uuid.UUID, settlements []domain.Settlement) error {
	if _, err := tx.Exec(ctx, `DELETE FROM occurrence_settlements WHERE household_id = $1 AND scheduled_transaction_id = $2`,
		tx.HouseholdID(), stream); err != nil {
		return fmt.Errorf("save occurrence settlements: %w", err)
	}

	for _, st := range settlements {
		_, err := tx.Exec(ctx, `INSERT INTO occurrence_settlements (household_id, scheduled_transaction_id, date, kind,
				transaction_id)
			VALUES ($1, $2, $3, $4, $5)`, tx.HouseholdID(), stream, st.Date, string(st.Kind), st.TransactionID)

		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation &&
			pgErr.ConstraintName == settlementsTransactionKey {
			return fmt.Errorf("save occurrence settlements: %w",
				&domain.InvalidOccurrenceMatchError{Reason: domain.MatchTransactionAlreadyMatched})
		}

		if err != nil {
			return fmt.Errorf("save occurrence settlements: %w", err)
		}
	}

	return nil
}

// ScheduledTransactionReader implements app.ScheduledTransactionReader.
type ScheduledTransactionReader struct{}

var _ app.ScheduledTransactionReader = ScheduledTransactionReader{}

// ScheduledTransactions implements app.ScheduledTransactionReader.
func (ScheduledTransactionReader) ScheduledTransactions(ctx context.Context, tx *eventstore.Tx, account *uuid.UUID,
) ([]app.ScheduledTransaction, error) {
	rows, err := tx.Query(ctx, `SELECT `+scheduledColumns+` FROM scheduled_transactions
		WHERE household_id = $1 AND NOT deleted
		  AND ($2::uuid IS NULL OR account_id = $2 OR counterpart_account_id = $2)`, tx.HouseholdID(), account)
	if err != nil {
		return nil, fmt.Errorf("list scheduled transactions: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.ScheduledTransaction, error) {
		id, f, err := scanScheduled(r)

		return app.ScheduledTransaction{ID: id, ScheduledTransactionState: f.State}, err
	})
	if err != nil {
		return nil, fmt.Errorf("list scheduled transactions: %w", err)
	}

	return list, nil
}

// MatchesOf implements app.ScheduledTransactionReader.
func (ScheduledTransactionReader) MatchesOf(ctx context.Context, tx *eventstore.Tx, transactions []uuid.UUID,
) (map[uuid.UUID]app.OccurrenceMatch, error) {
	out := map[uuid.UUID]app.OccurrenceMatch{}
	if len(transactions) == 0 {
		return out, nil
	}

	rows, err := tx.Query(ctx, `SELECT o.transaction_id, o.scheduled_transaction_id, s.name, o.date
		FROM occurrence_settlements o
		JOIN scheduled_transactions s ON s.household_id = o.household_id AND s.stream_id = o.scheduled_transaction_id
		WHERE o.household_id = $1 AND o.kind = 'MATCHED' AND o.transaction_id = ANY($2::uuid[])`,
		tx.HouseholdID(), transactions)
	if err != nil {
		return nil, fmt.Errorf("read occurrence matches: %w", err)
	}

	var (
		transaction uuid.UUID
		m           app.OccurrenceMatch
	)

	_, err = pgx.ForEachRow(rows, []any{&transaction, &m.ScheduledTransactionID, &m.Name, &m.Date}, func() error {
		out[transaction] = m

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read occurrence matches: %w", err)
	}

	return out, nil
}
