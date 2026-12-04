package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mumia/wallet-accountant/internal/ingestion/app"
	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// StatementImportFolds stores Statement import folds. A file is imported
// once per Connection: its unique index turns a concurrent import of the
// same file into a version conflict, so the retry finds the earlier import.
type StatementImportFolds struct{}

var _ eventstore.FoldStore[domain.StatementImportState] = StatementImportFolds{}

const statementImportColumns = `connection_id, account_id, file_hash, mapping_version, currency, export_balance::text,
	rows_imported, rows_skipped, rows_ignored, rows_total::text, opening_balance::text, balance_check, recorded_at,
	voided_at, suspected_duplicates, rows_ignored_in_closed_months, earliest_booking_month`

func scanStatementImport(row pgx.Row, extra ...any) (domain.StatementImportState, error) {
	var (
		s             domain.StatementImportState
		export, total string
		opening       *string
		balanceCheck  string
		voidedAt      *time.Time
		earliest      *string
	)

	dest := append([]any{
		&s.ConnectionID, &s.AccountID, &s.FileHash, &s.MappingVersion, &s.Currency, &export,
		&s.RowsImported, &s.RowsSkipped, &s.RowsIgnored, &total, &opening, &balanceCheck, &s.RecordedAt, &voidedAt,
		&s.SuspectedDuplicates, &s.RowsIgnoredInClosedMonths, &earliest,
	}, extra...)

	if err := row.Scan(dest...); err != nil {
		return s, err //nolint:wrapcheck // the callers wrap it
	}

	s.Recorded, s.BalanceCheck = true, domain.BalanceCheck(balanceCheck)

	if voidedAt != nil {
		s.VoidedAt = *voidedAt
	}

	if earliest != nil {
		s.EarliestBookingMonth = *earliest
	}

	var err error
	if s.ExportBalance, err = sharedkernel.ParseDecimal(export); err != nil {
		return s, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	if s.RowsTotal, err = sharedkernel.ParseDecimal(total); err != nil {
		return s, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	if opening != nil {
		d, err := sharedkernel.ParseDecimal(*opening)
		if err != nil {
			return s, err //nolint:wrapcheck // already wrapped by the shared kernel
		}

		s.OpeningBalance = &d
	}

	return s, nil
}

// Load implements eventstore.FoldStore.
func (StatementImportFolds) Load(ctx context.Context, tx *eventstore.Tx, id uuid.UUID) (eventstore.Fold[domain.StatementImportState], bool, error) {
	var f eventstore.Fold[domain.StatementImportState]

	s, err := scanStatementImport(tx.QueryRow(ctx, `SELECT `+statementImportColumns+`, version, schema_version
		FROM statement_imports WHERE household_id = $1 AND id = $2`, tx.HouseholdID(), id), &f.Version, &f.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.StatementImportState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.StatementImportState]{}, false, fmt.Errorf("load statement import: %w", err)
	}

	f.State = s

	return f, true, nil
}

// Save implements eventstore.FoldStore.
func (StatementImportFolds) Save(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, f eventstore.Fold[domain.StatementImportState], expected int64) error {
	s := f.State

	var opening *string
	if s.OpeningBalance != nil {
		opening = new(s.OpeningBalance.String())
	}

	var voidedAt *time.Time
	if s.Voided() {
		voidedAt = &s.VoidedAt
	}

	var earliest *string
	if s.EarliestBookingMonth != "" {
		earliest = &s.EarliestBookingMonth
	}

	args := []any{
		tx.HouseholdID(), id, s.ConnectionID, s.AccountID, s.FileHash, s.MappingVersion, s.Currency,
		s.ExportBalance.String(), s.RowsImported, s.RowsIgnored, s.RowsTotal.String(), opening, string(s.BalanceCheck),
		s.RecordedAt, f.Version, f.SchemaVersion, s.RowsSkipped, voidedAt, s.SuspectedDuplicates,
		s.RowsIgnoredInClosedMonths, earliest,
	}
	q := `INSERT INTO statement_imports (household_id, id, connection_id, account_id, file_hash, mapping_version, currency,
	          export_balance, rows_imported, rows_ignored, rows_total, opening_balance, balance_check, recorded_at,
	          version, schema_version, rows_skipped, voided_at, suspected_duplicates, rows_ignored_in_closed_months,
	          earliest_booking_month)
	      VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10, $11::numeric, $12::numeric, $13, $14, $15, $16, $17,
	              $18, $19, $20, $21)
	      ON CONFLICT (id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE statement_imports SET connection_id = $3, account_id = $4, file_hash = $5, mapping_version = $6,
		         currency = $7, export_balance = $8::numeric, rows_imported = $9, rows_ignored = $10,
		         rows_total = $11::numeric, opening_balance = $12::numeric, balance_check = $13, recorded_at = $14,
		         version = $15, schema_version = $16, rows_skipped = $17, voided_at = $18, suspected_duplicates = $19,
		         rows_ignored_in_closed_months = $20, earliest_booking_month = $21
		     WHERE household_id = $1 AND id = $2 AND version = $22`
	}

	tag, err := tx.Exec(ctx, q, args...)

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "statement_imports_file_idx" {
		return fmt.Errorf("%w: the file was imported concurrently", eventstore.ErrVersionConflict)
	}

	if err != nil {
		return fmt.Errorf("save statement import: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	return nil
}

// StatementImportReader implements app.StatementImportReader.
type StatementImportReader struct{}

var _ app.StatementImportReader = StatementImportReader{}

// StatementImports implements app.StatementImportReader, in the order the
// imports were recorded (see LatestImport).
func (StatementImportReader) StatementImports(ctx context.Context, tx *eventstore.Tx, connection uuid.UUID) ([]app.StatementImport, error) {
	rows, err := tx.Query(ctx, `SELECT `+statementImportColumns+`, id
		FROM statement_imports WHERE household_id = $1 AND connection_id = $2 ORDER BY recorded_at, id`, tx.HouseholdID(), connection)
	if err != nil {
		return nil, fmt.Errorf("list statement imports: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.StatementImport, error) {
		var i app.StatementImport

		s, err := scanStatementImport(r, &i.ID)
		i.State = s

		return i, err
	})
	if err != nil {
		return nil, fmt.Errorf("list statement imports: %w", err)
	}

	return list, nil
}

// ImportOfFile implements app.StatementImportReader. A voided import has
// released its file.
func (StatementImportReader) ImportOfFile(ctx context.Context, tx *eventstore.Tx, connection uuid.UUID, fileHash string) (uuid.UUID, bool, error) {
	var id uuid.UUID

	err := tx.QueryRow(ctx, `SELECT id FROM statement_imports
		WHERE household_id = $1 AND connection_id = $2 AND file_hash = $3 AND voided_at IS NULL`,
		tx.HouseholdID(), connection, fileHash).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}

	if err != nil {
		return uuid.Nil, false, fmt.Errorf("find statement import of file: %w", err)
	}

	return id, true, nil
}

// LockAccount implements app.StatementImportReader with a
// transaction-level advisory lock on the Account's imports: the Balance
// check reads every Imported transaction of the Account, which no unique
// index or fold version can guard.
func (StatementImportReader) LockAccount(ctx context.Context, tx *eventstore.Tx, account uuid.UUID) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ingestion.account-imports:' || $1::text, 0))`,
		account); err != nil {
		return fmt.Errorf("lock account imports: %w", err)
	}

	return nil
}

// LatestImport implements app.StatementImportReader: the import recorded
// last, as ImportedUpTo orders them. Not the greatest ID: an upload takes
// its ID before it waits for LockAccount, so IDs can be out of record order.
func (StatementImportReader) LatestImport(ctx context.Context, tx *eventstore.Tx, account uuid.UUID) (uuid.UUID, bool, error) {
	var id uuid.UUID

	err := tx.QueryRow(ctx, `SELECT id FROM statement_imports
		WHERE household_id = $1 AND account_id = $2 AND voided_at IS NULL ORDER BY recorded_at DESC, id DESC LIMIT 1`,
		tx.HouseholdID(), account).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}

	if err != nil {
		return uuid.Nil, false, fmt.Errorf("find the latest statement import: %w", err)
	}

	return id, true, nil
}

// AcceptedRows implements app.StatementImportReader in one grouped query.
func (StatementImportReader) AcceptedRows(ctx context.Context, tx *eventstore.Tx, connection uuid.UUID) (map[uuid.UUID]int, error) {
	rows, err := tx.Query(ctx, `SELECT t.statement_import_id, count(*)
		FROM imported_transactions t
		JOIN statement_imports s ON s.household_id = t.household_id AND s.id = t.statement_import_id
		WHERE t.household_id = $1 AND s.connection_id = $2 AND t.state = 'accepted'
		GROUP BY t.statement_import_id`, tx.HouseholdID(), connection)
	if err != nil {
		return nil, fmt.Errorf("count accepted rows: %w", err)
	}

	accepted := map[uuid.UUID]int{}

	var (
		id    uuid.UUID
		count int
	)

	if _, err := pgx.ForEachRow(rows, []any{&id, &count}, func() error {
		accepted[id] = count

		return nil
	}); err != nil {
		return nil, fmt.Errorf("count accepted rows: %w", err)
	}

	return accepted, nil
}

// RowsOf implements app.StatementImportReader.
func (StatementImportReader) RowsOf(ctx context.Context, tx *eventstore.Tx, statementImport uuid.UUID) ([]app.ImportRowState, error) {
	rows, err := tx.Query(ctx, `SELECT id, state FROM imported_transactions
		WHERE household_id = $1 AND statement_import_id = $2 ORDER BY id`, tx.HouseholdID(), statementImport)
	if err != nil {
		return nil, fmt.Errorf("list rows of statement import: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.ImportRowState, error) {
		var (
			row   app.ImportRowState
			state string
		)

		err := r.Scan(&row.ID, &state)
		row.State = domain.ImportedState(state)

		return row, err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return nil, fmt.Errorf("list rows of statement import: %w", err)
	}

	return list, nil
}

// ImportedSoFar implements app.StatementImportReader. The total is the
// pending, Accepted and kept rows: an undecided Suspected duplicate of a
// waiting import counts only once it is kept (spec "Later imports"). Its
// key does count, as every state's but Discarded; keys come in Booking
// date and import order, so a Suspected duplicate names the first row it
// resembles. A voided import's
// rows are all Discarded, and a voided first import's Opening balance
// doesn't count: it was reversed.
func (StatementImportReader) ImportedSoFar(ctx context.Context, tx *eventstore.Tx, account uuid.UUID) (app.ImportedSoFar, error) {
	var (
		soFar          app.ImportedSoFar
		opening, total string
	)

	err := tx.QueryRow(ctx, `SELECT
		    (SELECT COALESCE(SUM(opening_balance), 0)::text FROM statement_imports
		      WHERE household_id = $1 AND account_id = $2 AND voided_at IS NULL),
		    (SELECT COALESCE(SUM(amount), 0)::text FROM imported_transactions
		      WHERE household_id = $1 AND account_id = $2 AND state NOT IN ('discarded', 'suspected_duplicate'))`,
		tx.HouseholdID(), account).Scan(&opening, &total)
	if err != nil {
		return app.ImportedSoFar{}, fmt.Errorf("read account imports: %w", err)
	}

	if soFar.OpeningBalance, err = sharedkernel.ParseDecimal(opening); err != nil {
		return app.ImportedSoFar{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	if soFar.Total, err = sharedkernel.ParseDecimal(total); err != nil {
		return app.ImportedSoFar{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	rows, err := tx.Query(ctx, `SELECT id, bank_transaction_id, booking_date, amount::text, description
		FROM imported_transactions
		WHERE household_id = $1 AND account_id = $2 AND state <> 'discarded'
		ORDER BY booking_date, id`,
		tx.HouseholdID(), account)
	if err != nil {
		return app.ImportedSoFar{}, fmt.Errorf("read account imports: %w", err)
	}

	soFar.Keys, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.ImportedKey, error) {
		var (
			k      domain.ImportedKey
			amount string
		)

		if err := r.Scan(&k.ID, &k.BankTransactionID, &k.BookingDate, &amount, &k.Description); err != nil {
			return k, err //nolint:wrapcheck // wrapped below
		}

		d, err := sharedkernel.ParseDecimal(amount)
		k.Amount = d

		return k, err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return app.ImportedSoFar{}, fmt.Errorf("read account imports: %w", err)
	}

	return soFar, nil
}

// ImportedUpTo implements app.StatementImportReader. The Statement imports
// up to this one are those recorded no later than it: imports of one
// Account are recorded one after the other under LockAccount. Like
// ImportedSoFar, it leaves out voided imports' Opening balance and rows,
// and undecided Suspected duplicates: the import's own are all decided
// when its check runs, and an earlier waiting import's don't count yet.
func (StatementImportReader) ImportedUpTo(ctx context.Context, tx *eventstore.Tx, account, statementImport uuid.UUID,
) (app.ImportedSoFar, error) {
	var (
		upTo           app.ImportedSoFar
		opening, total string
	)

	err := tx.QueryRow(ctx, `SELECT
		    (SELECT COALESCE(SUM(opening_balance), 0)::text FROM statement_imports
		      WHERE household_id = $1 AND account_id = $2 AND voided_at IS NULL),
		    (SELECT COALESCE(SUM(t.amount), 0)::text FROM imported_transactions t
		       JOIN statement_imports i ON i.household_id = t.household_id AND i.id = t.statement_import_id
		      WHERE t.household_id = $1 AND t.account_id = $2 AND t.state NOT IN ('discarded', 'suspected_duplicate') AND i.voided_at IS NULL
		        AND (i.recorded_at, i.id) <= (SELECT recorded_at, id FROM statement_imports
		                                       WHERE household_id = $1 AND id = $3))`,
		tx.HouseholdID(), account, statementImport).Scan(&opening, &total)
	if err != nil {
		return app.ImportedSoFar{}, fmt.Errorf("read account imports up to %s: %w", statementImport, err)
	}

	if upTo.OpeningBalance, err = sharedkernel.ParseDecimal(opening); err != nil {
		return app.ImportedSoFar{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	if upTo.Total, err = sharedkernel.ParseDecimal(total); err != nil {
		return app.ImportedSoFar{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	return upTo, nil
}

// UndecidedSuspectedDuplicates implements app.StatementImportReader.
func (StatementImportReader) UndecidedSuspectedDuplicates(ctx context.Context, tx *eventstore.Tx, statementImport uuid.UUID,
) (int, error) {
	var n int

	if err := tx.QueryRow(ctx, `SELECT count(*) FROM imported_transactions
		WHERE household_id = $1 AND statement_import_id = $2 AND state = 'suspected_duplicate'`,
		tx.HouseholdID(), statementImport).Scan(&n); err != nil {
		return 0, fmt.Errorf("count undecided suspected duplicates: %w", err)
	}

	return n, nil
}

// AccountImports implements app.StatementImportReader with the same rules
// as MonthImports: Discarded rows (every row of a voided import) never
// count, and a voided import's check never does. An unchecked import blocks
// every month from the earliest Booking month of its rows, kept on its row.
func (StatementImportReader) AccountImports(ctx context.Context, tx *eventstore.Tx, account uuid.UUID,
) (app.AccountImports, error) {
	a := app.AccountImports{Months: map[string]app.RowCounts{}}

	rows, err := tx.Query(ctx, `SELECT to_char(booking_date, 'YYYY-MM'),
			count(*) FILTER (WHERE state = 'pending'), count(*) FILTER (WHERE state = 'suspected_duplicate')
		FROM imported_transactions
		WHERE household_id = $1 AND account_id = $2 AND state <> 'discarded'
		GROUP BY 1`, tx.HouseholdID(), account)
	if err != nil {
		return app.AccountImports{}, fmt.Errorf("count the account's unresolved imported transactions: %w", err)
	}

	var (
		month  string
		counts app.RowCounts
	)

	if _, err := pgx.ForEachRow(rows, []any{&month, &counts.Pending, &counts.SuspectedDuplicates}, func() error {
		a.Months[month] = counts

		return nil
	}); err != nil {
		return app.AccountImports{}, fmt.Errorf("count the account's unresolved imported transactions: %w", err)
	}

	unchecked, err := tx.Query(ctx, `SELECT id, balance_check, earliest_booking_month FROM statement_imports
		WHERE household_id = $1 AND account_id = $2 AND voided_at IS NULL
		  AND balance_check IN ('waiting', 'failed') AND earliest_booking_month IS NOT NULL
		ORDER BY id`, tx.HouseholdID(), account)
	if err != nil {
		return app.AccountImports{}, fmt.Errorf("list the account's unchecked statement imports: %w", err)
	}

	a.Unchecked, err = pgx.CollectRows(unchecked, func(r pgx.CollectableRow) (app.UncheckedImportFrom, error) {
		var (
			u     app.UncheckedImportFrom
			check string
		)

		err := r.Scan(&u.ID, &check, &u.From)
		u.BalanceCheck = domain.BalanceCheck(check)

		return u, err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return app.AccountImports{}, fmt.Errorf("list the account's unchecked statement imports: %w", err)
	}

	return a, nil
}

// UnresolvedRows implements app.StatementImportReader. Only pending and
// Suspected duplicate rows are read, which
// imported_transactions_state_idx covers.
func (StatementImportReader) UnresolvedRows(ctx context.Context, tx *eventstore.Tx, account *uuid.UUID,
) (map[uuid.UUID]app.RowCounts, error) {
	q := `SELECT account_id, count(*) FILTER (WHERE state = 'pending'),
			count(*) FILTER (WHERE state = 'suspected_duplicate')
		FROM imported_transactions
		WHERE household_id = $1 AND state IN ('pending', 'suspected_duplicate')`
	args := []any{tx.HouseholdID()}

	if account != nil {
		q += ` AND account_id = $2`
		args = append(args, *account)
	}

	rows, err := tx.Query(ctx, q+` GROUP BY account_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("count unresolved imported transactions: %w", err)
	}

	out := map[uuid.UUID]app.RowCounts{}

	var (
		id     uuid.UUID
		counts app.RowCounts
	)

	if _, err := pgx.ForEachRow(rows, []any{&id, &counts.Pending, &counts.SuspectedDuplicates}, func() error {
		out[id] = counts

		return nil
	}); err != nil {
		return nil, fmt.Errorf("count unresolved imported transactions: %w", err)
	}

	return out, nil
}

// PendingTotals implements app.StatementImportReader. Only pending rows
// are read.
func (StatementImportReader) PendingTotals(ctx context.Context, tx *eventstore.Tx,
) (map[uuid.UUID]app.PendingTotals, error) {
	rows, err := tx.Query(ctx, `SELECT account_id, count(*),
			COALESCE(sum(amount) FILTER (WHERE amount > 0), 0)::text,
			COALESCE(-sum(amount) FILTER (WHERE amount < 0), 0)::text
		FROM imported_transactions
		WHERE household_id = $1 AND state = 'pending'
		GROUP BY account_id`, tx.HouseholdID())
	if err != nil {
		return nil, fmt.Errorf("add up pending imported transactions: %w", err)
	}

	out := map[uuid.UUID]app.PendingTotals{}

	var (
		id                uuid.UUID
		count             int
		moneyIn, moneyOut string
	)

	if _, err := pgx.ForEachRow(rows, []any{&id, &count, &moneyIn, &moneyOut}, func() error {
		t := app.PendingTotals{Count: count}

		var err error
		if t.MoneyIn, err = sharedkernel.ParseDecimal(moneyIn); err != nil {
			return err //nolint:wrapcheck // wrapped below
		}

		if t.MoneyOut, err = sharedkernel.ParseDecimal(moneyOut); err != nil {
			return err //nolint:wrapcheck // wrapped below
		}

		out[id] = t

		return nil
	}); err != nil {
		return nil, fmt.Errorf("add up pending imported transactions: %w", err)
	}

	return out, nil
}

// MonthImports implements app.StatementImportReader. A voided import's rows
// are all Discarded, and its Balance check, even a waiting one, never
// counts. An import is relevant to the month when any of its rows, in any
// state, is booked in or before it.
func (StatementImportReader) MonthImports(ctx context.Context, tx *eventstore.Tx, account uuid.UUID, month time.Time,
) (app.MonthImports, error) {
	from := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	until := from.AddDate(0, 1, 0)

	var m app.MonthImports

	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state = 'pending'),
			count(*) FILTER (WHERE state = 'suspected_duplicate')
		FROM imported_transactions
		WHERE household_id = $1 AND account_id = $2 AND booking_date >= $3 AND booking_date < $4`,
		tx.HouseholdID(), account, from, until).Scan(&m.Pending, &m.SuspectedDuplicates); err != nil {
		return app.MonthImports{}, fmt.Errorf("count the month's unresolved imported transactions: %w", err)
	}

	rows, err := tx.Query(ctx, `SELECT s.id, s.balance_check FROM statement_imports s
		WHERE s.household_id = $1 AND s.account_id = $2 AND s.voided_at IS NULL
		  AND s.balance_check IN ('waiting', 'failed')
		  AND EXISTS (SELECT 1 FROM imported_transactions i
		              WHERE i.household_id = s.household_id AND i.statement_import_id = s.id AND i.booking_date < $3)
		ORDER BY s.id`, tx.HouseholdID(), account, until)
	if err != nil {
		return app.MonthImports{}, fmt.Errorf("list the month's unchecked statement imports: %w", err)
	}

	m.UncheckedImports, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.UncheckedImport, error) {
		var (
			u     app.UncheckedImport
			check string
		)

		err := r.Scan(&u.ID, &check)
		u.BalanceCheck = domain.BalanceCheck(check)

		return u, err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return app.MonthImports{}, fmt.Errorf("list the month's unchecked statement imports: %w", err)
	}

	return m, nil
}

// ImportedTransactionFolds stores Imported transaction folds.
type ImportedTransactionFolds struct{}

var _ eventstore.FoldStore[domain.ImportedTransactionState] = ImportedTransactionFolds{}

const importedColumns = `statement_import_id, account_id, state, line, booking_date, transaction_date, value_date,
	amount::text, currency, description, bank_payer, bank_payee, bank_merchant, party, bank_transaction_id, transaction_id,
	resembles_imported_transaction_id, category_id, COALESCE(category_source, ''), category_rule_ids, transfer_leg`

func scanImported(row pgx.Row, extra ...any) (domain.ImportedTransactionState, error) {
	var (
		s         domain.ImportedTransactionState
		state     string
		valueDate *time.Time
		amount    string
		booked    *uuid.UUID
		resembles *uuid.UUID
		category  *uuid.UUID
		source    string
	)

	dest := append([]any{
		&s.StatementImportID, &s.AccountID, &state, &s.Line, &s.BookingDate, &s.TransactionDate, &valueDate,
		&amount, &s.Currency, &s.Description, &s.Names.Payer, &s.Names.Payee, &s.Names.Merchant, &s.Party,
		&s.BankTransactionID, &booked, &resembles, &category, &source, &s.Source.RuleIDs, &s.TransferLeg,
	}, extra...)

	if err := row.Scan(dest...); err != nil {
		return s, err //nolint:wrapcheck // the callers wrap it
	}

	s.Imported, s.State = true, domain.ImportedState(state)
	s.Source.Kind = domain.SourceKind(source)

	if category != nil {
		s.CategoryID = *category
	}

	if len(s.Source.RuleIDs) == 0 {
		s.Source.RuleIDs = nil
	}

	if booked != nil {
		s.TransactionID = *booked
	}

	if resembles != nil {
		s.Resembles = *resembles
	}

	if valueDate != nil {
		s.ValueDate = *valueDate
	}

	d, err := sharedkernel.ParseDecimal(amount)
	s.Amount = d

	return s, err //nolint:wrapcheck // already wrapped by the shared kernel
}

// Load implements eventstore.FoldStore.
func (ImportedTransactionFolds) Load(ctx context.Context, tx *eventstore.Tx, id uuid.UUID) (eventstore.Fold[domain.ImportedTransactionState], bool, error) {
	var f eventstore.Fold[domain.ImportedTransactionState]

	s, err := scanImported(tx.QueryRow(ctx, `SELECT `+importedColumns+`, version, schema_version
		FROM imported_transactions WHERE household_id = $1 AND id = $2`, tx.HouseholdID(), id), &f.Version, &f.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.ImportedTransactionState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.ImportedTransactionState]{}, false, fmt.Errorf("load imported transaction: %w", err)
	}

	f.State = s

	return f, true, nil
}

// Save implements eventstore.FoldStore.
func (ImportedTransactionFolds) Save(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, f eventstore.Fold[domain.ImportedTransactionState], expected int64) error {
	s := f.State

	var valueDate *time.Time
	if !s.ValueDate.IsZero() {
		valueDate = &s.ValueDate
	}

	var booked *uuid.UUID
	if s.TransactionID != uuid.Nil {
		booked = &s.TransactionID
	}

	var resembles *uuid.UUID
	if s.Resembles != uuid.Nil {
		resembles = &s.Resembles
	}

	var category *uuid.UUID
	if s.CategoryID != uuid.Nil {
		category = &s.CategoryID
	}

	var source *string
	if s.Source.Kind != "" {
		source = new(string(s.Source.Kind))
	}

	ruleIDs := s.Source.RuleIDs
	if ruleIDs == nil {
		ruleIDs = []uuid.UUID{}
	}

	args := []any{
		tx.HouseholdID(), id, s.StatementImportID, s.AccountID, string(s.State), s.Line, s.BookingDate, s.TransactionDate,
		valueDate, s.Amount.String(), s.Currency, s.Description, s.Party, s.BankTransactionID, f.Version, f.SchemaVersion,
		booked, resembles, s.Names.Payer, s.Names.Payee, s.Names.Merchant, category, source, ruleIDs,
		domain.Normalise(s.Party), domain.DescriptionKey(s.Description), s.TransferLeg,
	}
	q := `INSERT INTO imported_transactions (household_id, id, statement_import_id, account_id, state, line, booking_date,
	          transaction_date, value_date, amount, currency, description, party, bank_transaction_id, version,
	          schema_version, transaction_id, resembles_imported_transaction_id, bank_payer, bank_payee, bank_merchant,
	          category_id, category_source, category_rule_ids, party_key, description_key, transfer_leg)
	      VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::numeric, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21,
	              $22, $23, $24, $25, $26, $27)
	      ON CONFLICT (id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE imported_transactions SET statement_import_id = $3, account_id = $4, state = $5, line = $6,
		         booking_date = $7, transaction_date = $8, value_date = $9, amount = $10::numeric, currency = $11,
		         description = $12, party = $13, bank_transaction_id = $14, version = $15, schema_version = $16,
		         transaction_id = $17, resembles_imported_transaction_id = $18, bank_payer = $19, bank_payee = $20,
		         bank_merchant = $21, category_id = $22, category_source = $23, category_rule_ids = $24, party_key = $25,
		         description_key = $26, transfer_leg = $27
		     WHERE household_id = $1 AND id = $2 AND version = $28`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save imported transaction: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	return nil
}

// ImportedTransactionReader implements app.ImportedTransactionReader.
type ImportedTransactionReader struct{}

var _ app.ImportedTransactionReader = ImportedTransactionReader{}

// ImportedTransactions implements app.ImportedTransactionReader.
func (ImportedTransactionReader) ImportedTransactions(ctx context.Context, tx *eventstore.Tx, account uuid.UUID,
	filter app.ImportedFilter,
) ([]app.ImportedTransaction, error) {
	var from, to *time.Time

	if !filter.Month.IsZero() {
		start, end := filter.Month, filter.Month.AddDate(0, 1, 0)
		from, to = &start, &end
	}

	var (
		afterDate *time.Time
		afterID   *uuid.UUID
	)

	if c := filter.After; c != nil {
		afterDate, afterID = &c.BookingDate, &c.ID
	}

	rows, err := tx.Query(ctx, `SELECT `+importedColumns+`, id FROM imported_transactions
		WHERE household_id = $1 AND account_id = $2
		  AND ($3 = '' OR state = $3)
		  AND ($4::date IS NULL OR (booking_date >= $4 AND booking_date < $5))
		  AND ($6::date IS NULL OR (booking_date, id) > ($6, $7::uuid))
		ORDER BY booking_date, id
		LIMIT $8`,
		tx.HouseholdID(), account, string(filter.State), from, to, afterDate, afterID, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("list imported transactions: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.ImportedTransaction, error) {
		var i app.ImportedTransaction

		s, err := scanImported(r, &i.ID)
		i.State = s

		return i, err
	})
	if err != nil {
		return nil, fmt.Errorf("list imported transactions: %w", err)
	}

	return list, nil
}

// ApplyCandidates implements app.ImportedTransactionReader.
func (ImportedTransactionReader) ApplyCandidates(ctx context.Context, tx *eventstore.Tx) ([]app.ApplyCandidate, error) {
	rows, err := tx.Query(ctx, `SELECT `+importedColumns+`, id, version FROM imported_transactions
		WHERE household_id = $1 AND state = $2 AND NOT transfer_leg AND category_source IS DISTINCT FROM $3
		ORDER BY id`,
		tx.HouseholdID(), string(domain.ImportedAccepted), string(domain.SourceManual))
	if err != nil {
		return nil, fmt.Errorf("list apply candidates: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.ApplyCandidate, error) {
		var c app.ApplyCandidate

		s, err := scanImported(r, &c.ID, &c.Version)
		c.State = s

		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("list apply candidates: %w", err)
	}

	return list, nil
}

// LockImported implements app.ImportedTransactionReader.
func (ImportedTransactionReader) LockImported(ctx context.Context, tx *eventstore.Tx, ids []uuid.UUID,
) (map[uuid.UUID]int64, error) {
	rows, err := tx.Query(ctx, `SELECT id, version FROM imported_transactions
		WHERE household_id = $1 AND id = ANY($2::uuid[]) ORDER BY id FOR UPDATE`, tx.HouseholdID(), ids)
	if err != nil {
		return nil, fmt.Errorf("lock imported transactions: %w", err)
	}

	out := make(map[uuid.UUID]int64, len(ids))

	var (
		id      uuid.UUID
		version int64
	)

	if _, err := pgx.ForEachRow(rows, []any{&id, &version}, func() error {
		out[id] = version

		return nil
	}); err != nil {
		return nil, fmt.Errorf("lock imported transactions: %w", err)
	}

	return out, nil
}

// PendingTransferRows implements app.ImportedTransactionReader.
func (ImportedTransactionReader) PendingTransferRows(ctx context.Context, tx *eventstore.Tx, q app.PendingRowQuery,
) ([]app.ImportedTransaction, error) {
	rows, err := tx.Query(ctx, `SELECT `+importedColumns+`, id FROM imported_transactions
		WHERE household_id = $1 AND account_id = ANY($2::uuid[]) AND state = $3
		  AND amount = $4::numeric AND currency = $5
		  AND transaction_date BETWEEN $6::date - $7::int AND $6::date + $7::int
		ORDER BY abs(transaction_date - $6::date), transaction_date, id`,
		tx.HouseholdID(), q.Accounts, string(domain.ImportedPending), q.Amount.String(), q.Currency,
		q.TransactionDate.Format(time.DateOnly), app.SuggestionWindowDays)
	if err != nil {
		return nil, fmt.Errorf("list pending transfer rows: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.ImportedTransaction, error) {
		var i app.ImportedTransaction

		s, err := scanImported(r, &i.ID)
		i.State = s

		return i, err
	})
	if err != nil {
		return nil, fmt.Errorf("list pending transfer rows: %w", err)
	}

	return list, nil
}

// LearnedCategories implements app.ImportedTransactionReader: for each key,
// the Category of the Household's latest Accepted row with a Category (not
// Uncategorised and not a Transfer leg: category_id is NULL for both) with
// the same normalised Party, or description for a key ByDescription, and
// the same direction; the latest Booking date wins, then the highest ID. A
// key with no such row is absent.
func (ImportedTransactionReader) LearnedCategories(ctx context.Context, tx *eventstore.Tx, keys []domain.LearnedKey,
) (map[domain.LearnedKey]uuid.UUID, error) {
	out := make(map[domain.LearnedKey]uuid.UUID, len(keys))
	if len(keys) == 0 {
		return out, nil
	}

	byDescription, values, in := make([]bool, len(keys)), make([]string, len(keys)), make([]bool, len(keys))
	for n, k := range keys {
		byDescription[n], values[n], in[n] = k.ByDescription, k.Key, k.Direction == domain.DirectionIn
	}

	// One branch of the UNION runs per key, each on its own partial index.
	rows, err := tx.Query(ctx, `SELECT q.by_description, q.key, q.money_in, l.category_id
		FROM unnest($2::bool[], $3::text[], $4::bool[]) AS q(by_description, key, money_in)
		JOIN LATERAL (
		    (SELECT t.category_id FROM imported_transactions t
		     WHERE NOT q.by_description AND t.household_id = $1 AND t.party_key = q.key
		       AND t.category_id IS NOT NULL AND (t.amount > 0) = q.money_in
		     ORDER BY t.booking_date DESC, t.id DESC LIMIT 1)
		    UNION ALL
		    (SELECT t.category_id FROM imported_transactions t
		     WHERE q.by_description AND t.household_id = $1 AND t.description_key = q.key
		       AND t.category_id IS NOT NULL AND (t.amount > 0) = q.money_in
		     ORDER BY t.booking_date DESC, t.id DESC LIMIT 1)
		) AS l ON true`, tx.HouseholdID(), byDescription, values, in)
	if err != nil {
		return nil, fmt.Errorf("find learned categories: %w", err)
	}

	defer rows.Close()

	for rows.Next() {
		var (
			k        domain.LearnedKey
			moneyIn  bool
			category uuid.UUID
		)

		if err := rows.Scan(&k.ByDescription, &k.Key, &moneyIn, &category); err != nil {
			return nil, fmt.Errorf("find learned categories: %w", err)
		}

		k.Direction = domain.DirectionOut
		if moneyIn {
			k.Direction = domain.DirectionIn
		}

		out[k] = category
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find learned categories: %w", err)
	}

	return out, nil
}

// SimilarCategories implements app.ImportedTransactionReader: for each key,
// the Categories of the Household's Accepted rows with a Category (not
// Uncategorised and not a Transfer leg: category_id is NULL for both), the
// key's direction and a normalised Party, or description for a key
// ByDescription, whose pg_trgm similarity() to the key's is at least
// domain.SimilarityThreshold. Each Category counts by its most similar row;
// the most similar come first, then by ID, and only the first
// domain.MaxSimilarSuggestions are kept. A key with no such row is absent.
func (ImportedTransactionReader) SimilarCategories(ctx context.Context, tx *eventstore.Tx, keys []domain.LearnedKey,
) (map[domain.LearnedKey][]uuid.UUID, error) {
	out := make(map[domain.LearnedKey][]uuid.UUID, len(keys))
	if len(keys) == 0 {
		return out, nil
	}

	// % is what the trigram indexes serve; it compares with this
	// transaction's threshold, so it keeps exactly the rows similarity()
	// does.
	if _, err := tx.Exec(ctx, `SELECT set_config('pg_trgm.similarity_threshold', $1, true)`,
		strconv.FormatFloat(domain.SimilarityThreshold, 'f', -1, 64)); err != nil {
		return nil, fmt.Errorf("find similar categories: %w", err)
	}

	byDescription, values, in := make([]bool, len(keys)), make([]string, len(keys)), make([]bool, len(keys))
	for n, k := range keys {
		byDescription[n], values[n], in[n] = k.ByDescription, k.Key, k.Direction == domain.DirectionIn
	}

	// One branch of the UNION runs per key, each on its own trigram index.
	rows, err := tx.Query(ctx, `SELECT q.by_description, q.key, q.money_in, s.category_id
		FROM unnest($2::bool[], $3::text[], $4::bool[]) WITH ORDINALITY AS q(by_description, key, money_in, n)
		JOIN LATERAL (
		    SELECT c.category_id, max(c.similarity) AS similarity
		    FROM (
		        SELECT t.category_id, similarity(t.party_key, q.key) AS similarity FROM imported_transactions t
		        WHERE NOT q.by_description AND t.household_id = $1 AND t.party_key % q.key
		          AND t.category_id IS NOT NULL AND (t.amount > 0) = q.money_in
		        UNION ALL
		        SELECT t.category_id, similarity(t.description_key, q.key) FROM imported_transactions t
		        WHERE q.by_description AND t.household_id = $1 AND t.description_key % q.key
		          AND t.category_id IS NOT NULL AND (t.amount > 0) = q.money_in
		    ) AS c
		    GROUP BY c.category_id
		    ORDER BY max(c.similarity) DESC, c.category_id
		    LIMIT $5
		) AS s ON true
		ORDER BY q.n, s.similarity DESC, s.category_id`,
		tx.HouseholdID(), byDescription, values, in, domain.MaxSimilarSuggestions)
	if err != nil {
		return nil, fmt.Errorf("find similar categories: %w", err)
	}

	defer rows.Close()

	for rows.Next() {
		var (
			k        domain.LearnedKey
			moneyIn  bool
			category uuid.UUID
		)

		if err := rows.Scan(&k.ByDescription, &k.Key, &moneyIn, &category); err != nil {
			return nil, fmt.Errorf("find similar categories: %w", err)
		}

		k.Direction = domain.DirectionOut
		if moneyIn {
			k.Direction = domain.DirectionIn
		}

		if !slices.Contains(out[k], category) {
			out[k] = append(out[k], category)
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find similar categories: %w", err)
	}

	return out, nil
}
