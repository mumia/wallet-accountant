package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mumia/wallet-accountant/internal/ledger/app"
	"github.com/mumia/wallet-accountant/internal/ledger/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// TransactionFolds stores Transaction folds, and with each one lookup row
// per Account Posting in account_postings, in the same database transaction
// (ADR-0011 "Reads").
type TransactionFolds struct{}

var _ eventstore.FoldStore[domain.TransactionState] = TransactionFolds{}

// Load implements eventstore.FoldStore.
func (TransactionFolds) Load(ctx context.Context, tx *eventstore.Tx, id uuid.UUID) (eventstore.Fold[domain.TransactionState], bool, error) {
	var (
		f         eventstore.Fold[domain.TransactionState]
		valueDate *time.Time
		postings  []byte
		imported  *uuid.UUID
		of, by    *uuid.UUID
		other     *uuid.UUID
		match     *uuid.UUID
	)

	err := tx.QueryRow(ctx, `SELECT opening_balance, booking_date, transaction_date, value_date, description, party,
		postings, imported_transaction_id, reversal_of_transaction_id, reversed_by_transaction_id, version,
		schema_version, counterpart_account_id, created_by_transfer, match_id
		FROM ledger_transactions WHERE household_id = $1 AND id = $2`, tx.HouseholdID(), id).
		Scan(&f.State.OpeningBalance, &f.State.BookingDate, &f.State.TransactionDate, &valueDate,
			&f.State.Description, &f.State.Party, &postings, &imported, &of, &by, &f.Version, &f.SchemaVersion,
			&other, &f.State.CreatedByTransfer, &match)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.TransactionState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.TransactionState]{}, false, fmt.Errorf("load transaction: %w", err)
	}

	f.State.Recorded = true

	if imported != nil {
		f.State.ImportedTransactionID = *imported
	}

	if of != nil {
		f.State.ReversalOf = *of
	}

	if by != nil {
		f.State.ReversedBy = *by
	}

	if other != nil {
		f.State.CounterpartAccountID = *other
	}

	if match != nil {
		f.State.MatchID = *match
	}

	if valueDate != nil {
		f.State.ValueDate = *valueDate
	}

	if err := json.Unmarshal(postings, &f.State.Postings); err != nil {
		return eventstore.Fold[domain.TransactionState]{}, false, fmt.Errorf("decode postings: %w", err)
	}

	return f, true, nil
}

// Save implements eventstore.FoldStore.
func (TransactionFolds) Save(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, f eventstore.Fold[domain.TransactionState], expected int64) error {
	s := f.State

	postings, err := json.Marshal(s.Postings)
	if err != nil {
		return fmt.Errorf("encode postings: %w", err)
	}

	var valueDate *time.Time
	if !s.ValueDate.IsZero() {
		valueDate = &s.ValueDate
	}

	var imported *uuid.UUID
	if s.ImportedTransactionID != uuid.Nil {
		imported = &s.ImportedTransactionID
	}

	args := []any{
		tx.HouseholdID(), id, s.OpeningBalance, s.BookingDate, s.TransactionDate, valueDate, s.Description, s.Party,
		postings, f.Version, f.SchemaVersion, imported, optionalID(s.ReversalOf), optionalID(s.ReversedBy),
		optionalID(s.CounterpartAccountID), s.CreatedByTransfer, optionalID(s.MatchID),
	}
	q := `INSERT INTO ledger_transactions (household_id, id, opening_balance, booking_date, transaction_date, value_date,
	          description, party, postings, version, schema_version, imported_transaction_id,
	          reversal_of_transaction_id, reversed_by_transaction_id, counterpart_account_id, created_by_transfer,
	          match_id)
	      VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
	      ON CONFLICT (id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE ledger_transactions SET opening_balance = $3, booking_date = $4, transaction_date = $5,
		         value_date = $6, description = $7, party = $8, postings = $9, version = $10, schema_version = $11,
		         imported_transaction_id = $12, reversal_of_transaction_id = $13, reversed_by_transaction_id = $14,
		         counterpart_account_id = $15, created_by_transfer = $16, match_id = $17
		     WHERE household_id = $1 AND id = $2 AND version = $18`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save transaction: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	if _, err := tx.Exec(ctx, `DELETE FROM account_postings WHERE household_id = $1 AND transaction_id = $2`,
		tx.HouseholdID(), id); err != nil {
		return fmt.Errorf("save account postings: %w", err)
	}

	for _, l := range s.AccountLines() {
		var category *uuid.UUID
		if l.CategoryID != uuid.Nil {
			category = &l.CategoryID
		}

		if _, err := tx.Exec(ctx, `INSERT INTO account_postings (household_id, transaction_id, ordinal, account_id,
				booking_date, transaction_date, description, amount, currency, category_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10)`,
			tx.HouseholdID(), id, l.Ordinal, l.AccountID, l.BookingDate, l.TransactionDate, l.Description,
			l.Amount.String(), l.Currency, category); err != nil {
			return fmt.Errorf("save account postings: %w", err)
		}
	}

	return nil
}

// optionalID is NULL for the zero ID.
func optionalID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}

	return &id
}

// TransactionReader implements app.TransactionReader.
type TransactionReader struct{}

var _ app.TransactionReader = TransactionReader{}

// AccountTransactions implements app.TransactionReader with the Account
// Postings' lookup rows, named with their Category.
func (TransactionReader) AccountTransactions(ctx context.Context, tx *eventstore.Tx, account uuid.UUID,
	filter app.TransactionFilter,
) ([]app.AccountTransaction, error) {
	var from, to *time.Time

	if !filter.Month.IsZero() {
		start, end := filter.Month, filter.Month.AddDate(0, 1, 0)
		from, to = &start, &end
	}

	var (
		afterDate *time.Time
		afterID   *uuid.UUID
		afterOrd  int
	)

	if c := filter.After; c != nil {
		afterDate, afterID, afterOrd = &c.BookingDate, &c.TransactionID, c.Ordinal
	}

	rows, err := tx.Query(ctx, `SELECT p.transaction_id, p.ordinal, p.booking_date, p.transaction_date, p.description,
			p.amount::text, p.currency, COALESCE(p.category_id, '00000000-0000-0000-0000-000000000000'),
			COALESCE(c.name, ''),
			COALESCE(t.reversal_of_transaction_id, '00000000-0000-0000-0000-000000000000'),
			COALESCE(t.reversed_by_transaction_id, '00000000-0000-0000-0000-000000000000'),
			COALESCE(t.imported_transaction_id, '00000000-0000-0000-0000-000000000000'),
			COALESCE(t.counterpart_account_id, '00000000-0000-0000-0000-000000000000'),
			COALESCE(t.match_id, '00000000-0000-0000-0000-000000000000'),
			t.created_by_transfer,
			`+matchInseparableColumn+`
		FROM account_postings p
		JOIN ledger_transactions t ON t.household_id = p.household_id AND t.id = p.transaction_id
		LEFT JOIN categories c ON c.household_id = p.household_id AND c.id = p.category_id
		`+matchInseparableJoins+`
		WHERE p.household_id = $1 AND p.account_id = $2
		  AND ($3::date IS NULL OR (p.booking_date >= $3 AND p.booking_date < $4))
		  AND ($5::date IS NULL OR (p.booking_date, p.transaction_id, p.ordinal) > ($5, $6::uuid, $7))
		  AND (NOT $9 OR (t.counterpart_account_id IS NOT NULL AND t.match_id IS NULL
		      AND t.reversed_by_transaction_id IS NULL))
		ORDER BY p.booking_date, p.transaction_id, p.ordinal
		LIMIT $8`,
		tx.HouseholdID(), account, from, to, afterDate, afterID, afterOrd, filter.Limit, filter.InTransit)
	if err != nil {
		return nil, fmt.Errorf("list account transactions: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.AccountTransaction, error) {
		var (
			t      app.AccountTransaction
			amount string
		)

		if err := r.Scan(&t.TransactionID, &t.Ordinal, &t.BookingDate, &t.TransactionDate, &t.Description, &amount,
			&t.Currency, &t.CategoryID, &t.CategoryName, &t.ReversalOf, &t.ReversedBy, &t.ImportedTransactionID,
			&t.CounterpartAccountID, &t.MatchID, &t.CreatedByTransfer, &t.MatchInseparable); err != nil {
			return t, err //nolint:wrapcheck // wrapped below
		}

		d, err := sharedkernel.ParseDecimal(amount)
		t.Amount = d

		return t, err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return nil, fmt.Errorf("list account transactions: %w", err)
	}

	return list, nil
}

// InternalCategory implements app.InternalCategories.
func (CategoryReader) InternalCategory(ctx context.Context, tx *eventstore.Tx, role domain.InternalRole) (uuid.UUID, error) {
	var id uuid.UUID

	err := tx.QueryRow(ctx, `SELECT id FROM categories WHERE household_id = $1 AND internal_role = $2`,
		tx.HouseholdID(), string(role)).Scan(&id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("find internal category %s: %w", role, err)
	}

	return id, nil
}

// TransferSuggestions implements app.TransactionReader with the Account
// Posting lookup rows of In transit legs.
func (TransactionReader) TransferSuggestions(ctx context.Context, tx *eventstore.Tx, q app.LegQuery,
) ([]uuid.UUID, error) {
	date := q.TransactionDate.Format(domain.DateLayout)

	rows, err := tx.Query(ctx, `SELECT p.transaction_id
		FROM account_postings p
		JOIN ledger_transactions t ON t.household_id = p.household_id AND t.id = p.transaction_id
		WHERE p.household_id = $1 AND p.account_id = ANY($2::uuid[]) AND t.counterpart_account_id = $3
		  AND t.match_id IS NULL AND t.reversed_by_transaction_id IS NULL
		  AND p.amount = $4::numeric AND p.currency = $5
		  AND p.transaction_date BETWEEN $6::date - $7::int AND $6::date + $7::int
		ORDER BY abs(p.transaction_date - $6::date), p.transaction_date, p.transaction_id`,
		tx.HouseholdID(), q.Accounts, q.RowAccount, q.Amount.Neg().String(), q.Currency, date,
		int(app.SuggestionWindow/(24*time.Hour)))
	if err != nil {
		return nil, fmt.Errorf("list transfer suggestions: %w", err)
	}

	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("list transfer suggestions: %w", err)
	}

	return ids, nil
}

// TransferCounterparts implements app.TransactionReader. Account IDs are
// UUIDv7, so the Accounts come in the order they were added.
func (TransactionReader) TransferCounterparts(ctx context.Context, tx *eventstore.Tx, account uuid.UUID,
	currency string,
) ([]app.TransferCounterpart, error) {
	rows, err := tx.Query(ctx, `SELECT id, kind FROM accounts
		WHERE household_id = $1 AND id <> $2 AND currency = $3 ORDER BY id`, tx.HouseholdID(), account, currency)
	if err != nil {
		return nil, fmt.Errorf("list transfer counterparts: %w", err)
	}

	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[app.TransferCounterpart])
	if err != nil {
		return nil, fmt.Errorf("list transfer counterparts: %w", err)
	}

	return list, nil
}

// matchInseparableColumn is whether the row's Match is Inseparable, as
// app.Transactions.inseparable decides it: either leg is a cash leg an
// Accept as Transfer recorded, or both are on cash Accounts. The other
// leg is on the Counterpart Account, as the Match checked. It reads the
// Posting p, its Transaction t and matchInseparableJoins; false without a
// Match.
const matchInseparableColumn = `t.match_id IS NOT NULL AND (t.created_by_transfer
				OR COALESCE(o.created_by_transfer, false)
				OR (COALESCE(a.kind = 'cash', false) AND COALESCE(ca.kind = 'cash', false)))`

// matchInseparableJoins are the other leg o and the two Accounts a and ca
// that matchInseparableColumn reads.
const matchInseparableJoins = `LEFT JOIN ledger_transactions o ON o.household_id = t.household_id
			AND o.match_id = t.match_id AND o.id <> t.id
		LEFT JOIN accounts a ON a.household_id = p.household_id AND a.id = p.account_id
		LEFT JOIN accounts ca ON ca.household_id = t.household_id AND ca.id = t.counterpart_account_id`

// BookedTransactions implements app.TransactionReader with the Account
// Posting lookup rows, named with their Category.
func (TransactionReader) BookedTransactions(ctx context.Context, tx *eventstore.Tx, accounts []uuid.UUID,
	from, to time.Time,
) ([]app.TransactionDetail, error) {
	rows, err := tx.Query(ctx, `SELECT p.transaction_id, p.account_id, p.amount::text, p.currency, p.booking_date,
			p.transaction_date, t.value_date, p.description, t.party,
			COALESCE(p.category_id, '00000000-0000-0000-0000-000000000000'), COALESCE(c.name, ''),
			COALESCE(t.imported_transaction_id, '00000000-0000-0000-0000-000000000000'),
			COALESCE(t.counterpart_account_id, '00000000-0000-0000-0000-000000000000'),
			COALESCE(t.match_id, '00000000-0000-0000-0000-000000000000'),
			t.created_by_transfer,
			`+matchInseparableColumn+`
		FROM account_postings p
		JOIN ledger_transactions t ON t.household_id = p.household_id AND t.id = p.transaction_id
		LEFT JOIN categories c ON c.household_id = p.household_id AND c.id = p.category_id
		`+matchInseparableJoins+`
		WHERE p.household_id = $1 AND p.account_id = ANY($2::uuid[])
		  AND p.transaction_date BETWEEN $3::date AND $4::date
		  AND t.reversal_of_transaction_id IS NULL AND t.reversed_by_transaction_id IS NULL
		ORDER BY p.transaction_date, p.transaction_id, p.account_id`,
		tx.HouseholdID(), accounts, from.Format(domain.DateLayout), to.Format(domain.DateLayout))
	if err != nil {
		return nil, fmt.Errorf("list booked transactions: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.TransactionDetail, error) {
		var (
			d         app.TransactionDetail
			amount    string
			valueDate *time.Time
		)

		if err := r.Scan(&d.ID, &d.AccountID, &amount, &d.Currency, &d.BookingDate, &d.TransactionDate, &valueDate,
			&d.Description, &d.Party, &d.CategoryID, &d.CategoryName, &d.ImportedTransactionID,
			&d.CounterpartAccountID, &d.MatchID, &d.CreatedByTransfer, &d.MatchInseparable); err != nil {
			return d, err //nolint:wrapcheck // wrapped below
		}

		if valueDate != nil {
			d.ValueDate = *valueDate
		}

		v, err := sharedkernel.ParseDecimal(amount)
		d.Amount = v

		return d, err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return nil, fmt.Errorf("list booked transactions: %w", err)
	}

	return list, nil
}
