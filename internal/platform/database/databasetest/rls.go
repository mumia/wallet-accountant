package databasetest

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// These helpers prove that row-level security isolates a table on its own,
// with every query filter bypassed (ADR-0014, ADR-0030, spec "Testing
// Decisions"). They work at the PostgreSQL adapter level on purpose: each
// table a migration adds gets one call, and the migration test lists which.

// HouseholdTable describes a Household-scoped table for
// AssertHouseholdIsolation.
type HouseholdTable struct {
	// Name is the table's name.
	Name string
	// Setup, if set, inserts the rows Insert depends on (for example a
	// parent row) in the Household's scope.
	Setup func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error
	// Insert inserts one row of the table for the Household. Its realm_id
	// defaults to the transaction's Realm.
	Insert func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error
}

// AssertHouseholdIsolation proves, as wa_app and without filtering any
// query, that a transaction set to one Household neither sees nor writes
// another Household's rows of the table, nor moves its own to another
// Realm; that the same Household ID set with another Realm, Realm scope and
// instance scope see none of them; and that instance scope writes none.
// It seeds each Household's row in households first, as the composite
// foreign key requires, unless the table is households itself.
func AssertHouseholdIsolation(t *testing.T, urls URLs, table HouseholdTable) {
	t.Helper()

	ctx := context.Background()
	r1, r2 := uuid.New(), uuid.New()
	h1, h2 := uuid.New(), uuid.New()

	SeedRealm(t, urls, r1)
	SeedRealm(t, urls, r2)

	for _, h := range []uuid.UUID{h1, h2} {
		if table.Name != "households" {
			SeedHousehold(t, urls, r1, h)
		}

		InScope(t, urls.App, r1, h, func(tx pgx.Tx) {
			if table.Setup != nil {
				mustSucceed(t, tx, "setup "+table.Name, func() error { return table.Setup(ctx, tx, h) })
			}

			mustSucceed(t, tx, "insert into "+table.Name, func() error { return table.Insert(ctx, tx, h) })
		})
	}

	InScope(t, urls.App, r1, h1, func(tx pgx.Tx) {
		if n := count(t, tx, table.Name); n != 1 {
			t.Errorf("%s: a Household sees %d rows unfiltered, want only its own 1", table.Name, n)
		}

		mustBeRefused(t, tx, "inserting another Household's row into "+table.Name,
			func() error { return table.Insert(ctx, tx, h2) })
		mustBeRefused(t, tx, "moving a row of "+table.Name+" to another Household", func() error {
			_, err := tx.Exec(ctx, "UPDATE "+table.Name+" SET household_id = $1", h2)

			return err //nolint:wrapcheck // checked by mustBeRefused
		})
		mustBeRefused(t, tx, "moving a row of "+table.Name+" to another Realm", func() error {
			_, err := tx.Exec(ctx, "UPDATE "+table.Name+" SET realm_id = $1", r2)

			return err //nolint:wrapcheck // checked by mustBeRefused
		})

		for _, statement := range []string{"UPDATE " + table.Name + " SET household_id = household_id", "DELETE FROM " + table.Name} {
			mustTouchAtMost(t, tx, statement, 1)
		}
	})

	InScope(t, urls.App, r2, h1, func(tx pgx.Tx) {
		if n := count(t, tx, table.Name); n != 0 {
			t.Errorf("%s: the Household's ID set with another Realm sees %d rows, want 0", table.Name, n)
		}

		mustTouchAtMost(t, tx, "DELETE FROM "+table.Name, 0)
	})

	InScope(t, urls.App, r1, uuid.Nil, func(tx pgx.Tx) {
		if n := count(t, tx, table.Name); n != 0 {
			t.Errorf("%s: Realm scope sees %d Household rows, want 0", table.Name, n)
		}

		mustTouchAtMost(t, tx, "DELETE FROM "+table.Name, 0)
	})

	InScope(t, urls.App, uuid.Nil, uuid.Nil, func(tx pgx.Tx) {
		if n := count(t, tx, table.Name); n != 0 {
			t.Errorf("%s: instance scope sees %d Household rows, want 0", table.Name, n)
		}

		mustBeRefused(t, tx, "inserting a Household row of "+table.Name+" in instance scope",
			func() error { return table.Insert(ctx, tx, h1) })
	})

	// Both Households' rows are still there.
	for _, h := range []uuid.UUID{h1, h2} {
		InScope(t, urls.App, r1, h, func(tx pgx.Tx) {
			if n := count(t, tx, table.Name); n != 1 {
				t.Errorf("%s: Household %s has %d rows after the attempts, want 1", table.Name, h, n)
			}
		})
	}
}

// RealmTable describes a Realm-scoped table for AssertRealmIsolation.
type RealmTable struct {
	// Name is the table's name.
	Name string
	// Setup, if set, inserts the rows Insert depends on in the Realm's
	// scope.
	Setup func(ctx context.Context, tx pgx.Tx, realm uuid.UUID) error
	// Insert inserts one row of the table for the Realm, naming realm_id,
	// so that inserting another Realm's row can be tried.
	Insert func(ctx context.Context, tx pgx.Tx, realm uuid.UUID) error
}

// AssertRealmIsolation proves, as wa_app and without filtering any query,
// that a transaction set to one Realm, alone or with a Household, sees its
// Realm's rows of the table and neither sees nor writes another Realm's,
// and that instance scope neither sees nor writes any of them (ADR-0030).
func AssertRealmIsolation(t *testing.T, urls URLs, table RealmTable) {
	t.Helper()

	ctx := context.Background()
	r1, r2 := uuid.New(), uuid.New()

	for _, r := range []uuid.UUID{r1, r2} {
		SeedRealm(t, urls, r)

		InScope(t, urls.App, r, uuid.Nil, func(tx pgx.Tx) {
			if table.Setup != nil {
				mustSucceed(t, tx, "setup "+table.Name, func() error { return table.Setup(ctx, tx, r) })
			}

			mustSucceed(t, tx, "insert into "+table.Name, func() error { return table.Insert(ctx, tx, r) })
		})
	}

	InScope(t, urls.App, r1, uuid.Nil, func(tx pgx.Tx) {
		if n := count(t, tx, table.Name); n != 1 {
			t.Errorf("%s: a Realm sees %d rows unfiltered, want only its own 1", table.Name, n)
		}

		mustBeRefused(t, tx, "inserting another Realm's row into "+table.Name,
			func() error { return table.Insert(ctx, tx, r2) })
		mustBeRefused(t, tx, "moving a row of "+table.Name+" to another Realm", func() error {
			_, err := tx.Exec(ctx, "UPDATE "+table.Name+" SET realm_id = $1", r2)

			return err //nolint:wrapcheck // checked by mustBeRefused
		})

		for _, statement := range []string{"UPDATE " + table.Name + " SET realm_id = realm_id", "DELETE FROM " + table.Name} {
			mustTouchAtMost(t, tx, statement, 1)
		}
	})

	InScope(t, urls.App, r1, uuid.New(), func(tx pgx.Tx) {
		if n := count(t, tx, table.Name); n != 1 {
			t.Errorf("%s: a Household of the Realm sees %d of its Realm's rows, want 1", table.Name, n)
		}

		mustBeRefused(t, tx, "inserting another Realm's row into "+table.Name+" from a Household",
			func() error { return table.Insert(ctx, tx, r2) })
	})

	InScope(t, urls.App, uuid.Nil, uuid.Nil, func(tx pgx.Tx) {
		if n := count(t, tx, table.Name); n != 0 {
			t.Errorf("%s: instance scope sees %d Realm rows, want 0", table.Name, n)
		}

		mustBeRefused(t, tx, "inserting a Realm row of "+table.Name+" in instance scope",
			func() error { return table.Insert(ctx, tx, r1) })
		mustTouchAtMost(t, tx, "DELETE FROM "+table.Name, 0)
	})

	for _, r := range []uuid.UUID{r1, r2} {
		InScope(t, urls.App, r, uuid.Nil, func(tx pgx.Tx) {
			if n := count(t, tx, table.Name); n != 1 {
				t.Errorf("%s: Realm %s has %d rows after the attempts, want 1", table.Name, r, n)
			}
		})
	}
}

// AssertInstanceScopeOnly proves, as wa_app and without filtering any
// query, that a transaction set to a Realm, or to a Household, neither sees
// nor writes the rows of an instance-level table (ADR-0017, ADR-0030).
// insert inserts one row.
func AssertInstanceScopeOnly(t *testing.T, urls URLs, table string, insert func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()

	ctx := context.Background()

	InScope(t, urls.App, uuid.Nil, uuid.Nil, func(tx pgx.Tx) {
		mustSucceed(t, tx, "insert into "+table, func() error { return insert(ctx, tx) })
	})

	for scope, household := range map[string]uuid.UUID{"a Realm": uuid.Nil, "a Household": uuid.New()} {
		InScope(t, urls.App, uuid.New(), household, func(tx pgx.Tx) {
			if n := count(t, tx, table); n != 0 {
				t.Errorf("%s: %s sees %d instance rows, want 0", table, scope, n)
			}

			mustBeRefused(t, tx, "inserting into "+table+" with "+scope+" set", func() error { return insert(ctx, tx) })
			mustTouchAtMost(t, tx, "DELETE FROM "+table, 0)
		})
	}

	InScope(t, urls.App, uuid.Nil, uuid.Nil, func(tx pgx.Tx) {
		if n := count(t, tx, table); n != 1 {
			t.Errorf("%s: instance scope sees %d rows after the attempts, want 1", table, n)
		}
	})
}

// SeedRealm adds the Realm to the registry as wa_owner, so that rows can
// refer to it.
func SeedRealm(t *testing.T, urls URLs, realm uuid.UUID) {
	t.Helper()

	ownerExec(t, urls.Owner, `INSERT INTO realms (realm_id, created_at) VALUES ($1, now()) ON CONFLICT DO NOTHING`, realm)
}

// SeedHousehold adds a Household of the Realm, and the Realm, as wa_owner,
// so that a Household-scoped row can refer to it: (realm_id, household_id)
// is a foreign key to households (ADR-0030).
func SeedHousehold(t *testing.T, urls URLs, realm, household uuid.UUID) {
	t.Helper()

	SeedRealm(t, urls, realm)
	ownerExec(t, urls.Owner, `INSERT INTO households (realm_id, household_id, name, base_currency, version, schema_version)
		VALUES ($1, $2, 'Seeded', 'EUR', 1, 1) ON CONFLICT DO NOTHING`, realm, household)
}

// NewHousehold seeds a new Household in a new Realm, as SeedHousehold
// does, and returns their IDs, for an adapter test that writes a
// Household's rows.
func NewHousehold(t *testing.T, urls URLs) (realm, household uuid.UUID) {
	t.Helper()

	realm, household = uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	SeedHousehold(t, urls, realm, household)

	return realm, household
}

func ownerExec(t *testing.T, ownerURL, sql string, args ...any) {
	t.Helper()

	ctx := context.Background()

	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatalf("connect as owner: %v", err)
	}
	defer conn.Close(ctx)

	if _, err := conn.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// InScope runs fn in a committed transaction on url with app.realm_id set
// to realm and app.household_id to household. uuid.Nil leaves a setting
// empty, so uuid.Nil for both is instance scope.
func InScope(t *testing.T, url string, realm, household uuid.UUID, fn func(pgx.Tx)) {
	t.Helper()

	ctx := context.Background()

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)

	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.realm_id', $1, true), set_config('app.household_id', $2, true)",
			setting(realm), setting(household)); err != nil {
			return err //nolint:wrapcheck // reported below
		}

		fn(tx)

		return nil
	})
	if err != nil {
		t.Fatalf("transaction: %v", err)
	}
}

func setting(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}

	return id.String()
}

func count(t *testing.T, tx pgx.Tx, table string) int {
	t.Helper()

	var n int
	if err := tx.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}

	return n
}

// mustSucceed runs fn and fails the test if it errs.
func mustSucceed(t *testing.T, _ pgx.Tx, what string, fn func() error) {
	t.Helper()

	if err := fn(); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

// mustBeRefused runs fn in a savepoint and fails the test unless row-level
// security (or a missing privilege) refuses it.
func mustBeRefused(t *testing.T, tx pgx.Tx, what string, fn func() error) {
	t.Helper()

	err := inSavepoint(tx, fn)
	if refused := err != nil &&
		(strings.Contains(err.Error(), "row-level security") || strings.Contains(err.Error(), "permission denied")); !refused {
		t.Errorf("%s: err = %v, want a row-level security violation", what, err)
	}
}

// mustTouchAtMost runs an unfiltered statement, then undoes it, and fails
// the test if it affected more than the transaction's own rows (own): row-level
// security must hide everyone else's. A missing privilege is fine.
func mustTouchAtMost(t *testing.T, tx pgx.Tx, statement string, own int64) {
	t.Helper()

	var affected int64

	err := inSavepoint(tx, func() error {
		tag, err := tx.Exec(context.Background(), statement)
		affected = tag.RowsAffected()

		return err //nolint:wrapcheck // checked below
	})

	switch {
	case err != nil && !strings.Contains(err.Error(), "permission denied"):
		t.Errorf("%s: %v", statement, err)
	case affected > own:
		t.Errorf("%s affected %d rows, want at most the transaction's own %d", statement, affected, own)
	}
}

// inSavepoint runs fn and always rolls back to before it, so an expected
// error leaves the transaction usable and an attempt changes nothing.
func inSavepoint(tx pgx.Tx, fn func() error) error {
	ctx := context.Background()

	if _, err := tx.Exec(ctx, "SAVEPOINT attempt"); err != nil {
		return err //nolint:wrapcheck // a test helper
	}

	err := fn()

	if _, rerr := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT attempt"); rerr != nil && err == nil {
		return rerr //nolint:wrapcheck // a test helper
	}

	return err
}
