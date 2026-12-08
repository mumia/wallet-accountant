//go:build integration

package migrations_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mumia/wallet-accountant/internal/platform/database/databasetest"
	"github.com/mumia/wallet-accountant/internal/platform/database/migrations"
)

// These tests sit at the PostgreSQL adapter level on purpose: they prove that
// row-level security on the event store blocks access on its own, without
// any query filter (ADR-0014, ADR-0030).

func TestMigrationsAreRepeatable(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)

	// The second run goes through databasetest.Migrate too: it sets the
	// cluster-wide role passwords, which must not race other tests' runs.
	databasetest.Migrate(t, func() error { return migrations.Up(t.Context(), urls.Owner, urls.App, urls.Reader) })
}

// Every table is classified here, so a new one can't skip row-level
// security: each Realm-isolated table is covered by AssertRealmIsolation or
// AssertHouseholdIsolation in its context's adapter tests, each
// instance-scope table by AssertInstanceScopeOnly (spec "Testing
// Decisions").
var (
	// householdIsolated tables hold one Household's rows: realm_id,
	// household_id and the household_isolation policy.
	householdIsolated = []string{
		"households", "household_members", "categories", "idempotency_responses", "accounts", "connections",
		"account_months", "ledger_transactions", "account_postings", "statement_imports", "imported_transactions",
		"notifications", "notification_reads", "household_invitations", "matches", "rules", "rule_applications",
		"rule_application_items", "budgets", "budget_actual_postings", "scheduled_transactions",
		"occurrence_settlements",
	}
	// realmIsolated tables hold one Realm's rows with no Household:
	// realm_id and the realm_isolation policy.
	realmIsolated = []string{
		"realm_folds", "operators", "admissions", "invitations", "user_households", "realm_notifications",
		"realm_notification_reads", "realm_idempotency_responses",
	}
	// instanceScopeOnly tables belong to no Realm (ADR-0030):
	// users, the identity lookup, the code lookup and the Realm registry,
	// plus idempotency_keys, which is reserved before the request's scope is
	// known and holds only hashes and the IDs of where its response is
	// stored (conventions.md, "Idempotency").
	instanceScopeOnly = []string{"users", "user_identities", "invitation_codes", "realms", "idempotency_keys"}
	// withoutRowLevelSecurity tables are infrastructure that holds no
	// tenant data: Watermill's offsets and the IDs of handled events. The
	// event store has its own policy, tested below.
	withoutRowLevelSecurity = []string{"watermill_offsets_events", "processed_events", "schema_migrations"}
)

func TestEveryTableIsClassifiedByItsScope(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)
	ctx := context.Background()

	conn, err := pgx.Connect(ctx, urls.Owner)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	rows, err := conn.Query(ctx, `
		SELECT c.relname, c.relrowsecurity AND c.relforcerowsecurity,
		       COALESCE((SELECT a.attnotnull FROM pg_attribute a
		                 WHERE a.attrelid = c.oid AND a.attname = 'realm_id' AND NOT a.attisdropped), false),
		       COALESCE((SELECT array_agg(p.polname::text ORDER BY p.polname) FROM pg_policy p WHERE p.polrelid = c.oid), '{}')
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind = 'r'`)
	if err != nil {
		t.Fatal(err)
	}

	type table struct {
		forced, realmNotNull bool
		policies             []string
	}

	tables := map[string]table{}

	var (
		name string
		tb   table
	)

	if _, err := pgx.ForEachRow(rows, []any{&name, &tb.forced, &tb.realmNotNull, &tb.policies}, func() error {
		tables[name] = tb

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// realmNotNull is checked only for isolated tables: an instance-scope
	// table may name a Realm as data, as realms and invitation_codes do.
	want := func(names []string, forced, realmNotNull bool, policy string) {
		for _, n := range names {
			got, ok := tables[n]
			if !ok {
				t.Errorf("%s: classified but missing", n)

				continue
			}

			delete(tables, n)

			if got.forced != forced || (realmNotNull && !got.realmNotNull) ||
				(policy == "" && len(got.policies) != 0) || (policy != "" && !slices.Equal(got.policies, []string{policy})) {
				t.Errorf("%s: forced row-level security %v, realm_id NOT NULL %v, policies %v; want %v, %v, [%s]",
					n, got.forced, got.realmNotNull, got.policies, forced, realmNotNull, policy)
			}
		}
	}

	want(householdIsolated, true, true, "household_isolation")
	want(realmIsolated, true, true, "realm_isolation")
	want(instanceScopeOnly, true, false, "instance_scope_only")
	want([]string{"event_store"}, true, false, "realm_household_or_instance")
	want(withoutRowLevelSecurity, false, false, "")

	for n := range tables {
		t.Errorf("%s is not classified: add it to one of the lists in this test and cover it with "+
			"AssertHouseholdIsolation, AssertRealmIsolation or AssertInstanceScopeOnly", n)
	}
}

func TestTheRealmsMigrationEmptiesEveryTable(t *testing.T) {
	t.Parallel()
	urls := databasetest.NewEmpty(t)
	ctx := context.Background()

	databasetest.Migrate(t, func() error { return migrations.UpTo(urls.Owner, beforeRealms) })

	owner, err := pgx.Connect(ctx, urls.Owner)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close(ctx)

	household, user := uuid.New(), uuid.New()

	for _, q := range []string{
		`INSERT INTO households (household_id, name, base_currency, version, schema_version) VALUES ($1, 'H', 'EUR', 1, 1)`,
		`INSERT INTO event_store (id, source, type, subject, time, datacontenttype, householdid, streamtype, streamversion, data)
		 VALUES (gen_random_uuid(), '/households', 'io.walletaccountant.households.household.created.v1', $1, now(),
		         'application/json', $1, 'households.household', 1, '{}')`,
	} {
		if _, err := owner.Exec(ctx, q, household); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := owner.Exec(ctx, `INSERT INTO users (id, oidc_issuer, oidc_subject, invitation_id, is_instance_administrator,
		version, schema_version) VALUES ($1, 'https://issuer.example', 'alice', $1, true, 1, 1)`, user); err != nil {
		t.Fatal(err)
	}

	databasetest.Migrate(t, func() error { return migrations.Up(ctx, urls.Owner, urls.App, urls.Reader) })

	for _, table := range []string{"households", "event_store", "users"} {
		var n int
		if err := owner.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatal(err)
		}

		if n != 0 {
			t.Errorf("%s has %d rows after the Realms migration, want it emptied", table, n)
		}
	}
}

// The last migration before Realms.
const beforeRealms = 37

func TestEventStoreAdmitsOnlyTheRealmAndHouseholdThatAreSet(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)
	r1, r2 := uuid.New(), uuid.New()
	h1, h2 := uuid.New(), uuid.New()

	inScope(t, urls.App, r1, h1, func(tx pgx.Tx) { insertEvent(t, tx, r1, h1) })
	inScope(t, urls.App, r1, h2, func(tx pgx.Tx) { insertEvent(t, tx, r1, h2) })
	inScope(t, urls.App, r1, uuid.Nil, func(tx pgx.Tx) { insertEvent(t, tx, r1, uuid.Nil) })
	inScope(t, urls.App, r2, uuid.Nil, func(tx pgx.Tx) { insertEvent(t, tx, r2, uuid.Nil) })

	inScope(t, urls.App, r1, h1, func(tx pgx.Tx) {
		if n := countEvents(t, tx); n != 2 {
			t.Errorf("Household 1 sees %d events, want its own and its Realm's: 2", n)
		}

		mustBeRefused(t, tryInsertEvent(tx, r1, h2), "inserting another Household's event")
		mustBeRefused(t, tryInsertEvent(tx, r2, uuid.Nil), "inserting another Realm's event")
		mustBeRefused(t, tryInsertEvent(tx, uuid.Nil, uuid.Nil), "inserting an instance-level event")
	})

	inScope(t, urls.App, r2, h1, func(tx pgx.Tx) {
		if n := countEvents(t, tx); n != 1 {
			t.Errorf("the Household's ID set with another Realm sees %d events, want only that Realm's 1", n)
		}

		mustBeRefused(t, tryInsertEvent(tx, r1, h1), "inserting an event of a Household in another Realm")
	})

	inScope(t, urls.App, r1, uuid.Nil, func(tx pgx.Tx) {
		if n := countEvents(t, tx); n != 1 {
			t.Errorf("Realm scope sees %d events, want only the Realm's 1", n)
		}

		mustBeRefused(t, tryInsertEvent(tx, r1, h1), "inserting a Household's event in Realm scope")
	})

	inScope(t, urls.App, uuid.Nil, uuid.Nil, func(tx pgx.Tx) {
		if n := countEvents(t, tx); n != 0 {
			t.Errorf("instance scope sees %d Realm and Household events, want 0", n)
		}

		mustBeRefused(t, tryInsertEvent(tx, r1, uuid.Nil), "inserting a Realm's event in instance scope")
	})
}

func TestInstanceLevelEventsOnlyInInstanceScope(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)
	r1, h1 := uuid.New(), uuid.New()

	inScope(t, urls.App, uuid.Nil, uuid.Nil, func(tx pgx.Tx) {
		insertEvent(t, tx, uuid.Nil, uuid.Nil)

		if n := countEvents(t, tx); n != 1 {
			t.Errorf("instance scope sees %d instance-level events, want 1", n)
		}
	})

	for scope, household := range map[string]uuid.UUID{"a Realm": uuid.Nil, "a Household": h1} {
		inScope(t, urls.App, r1, household, func(tx pgx.Tx) {
			if n := countEvents(t, tx); n != 0 {
				t.Errorf("%s sees %d instance-level events, want 0", scope, n)
			}

			mustBeRefused(t, tryInsertEvent(tx, uuid.Nil, uuid.Nil), "inserting an instance-level event with "+scope+" set")
		})
	}
}

func TestReaderSeesEveryEventButWritesNothing(t *testing.T) {
	t.Parallel()
	urls := databasetest.New(t)
	r1, r2 := uuid.New(), uuid.New()
	h1, h2 := uuid.New(), uuid.New()

	inScope(t, urls.App, r1, h1, func(tx pgx.Tx) { insertEvent(t, tx, r1, h1) })
	inScope(t, urls.App, r2, h2, func(tx pgx.Tx) { insertEvent(t, tx, r2, h2) })
	inScope(t, urls.App, r2, uuid.Nil, func(tx pgx.Tx) { insertEvent(t, tx, r2, uuid.Nil) })
	inScope(t, urls.App, uuid.Nil, uuid.Nil, func(tx pgx.Tx) { insertEvent(t, tx, uuid.Nil, uuid.Nil) })

	inScope(t, urls.Reader, uuid.Nil, uuid.Nil, func(tx pgx.Tx) {
		if n := countEvents(t, tx); n != 4 {
			t.Errorf("reader sees %d events, want 4", n)
		}
	})

	inScope(t, urls.Reader, r1, h1, func(tx pgx.Tx) {
		err := tryInsertEvent(tx, r1, h1)
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("reader inserting an event: err = %v, want permission denied", err)
		}
	})

	inScope(t, urls.App, r1, h1, func(tx pgx.Tx) {
		_, err := tx.Exec(t.Context(), "UPDATE event_store SET type = 'changed'")
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("wa_app updating an event: err = %v, want permission denied", err)
		}
	})
}

func TestUsersAndTheirLookupsAreOnlyInInstanceScope(t *testing.T) {
	t.Parallel()
	for table, insert := range map[string]func(ctx context.Context, tx pgx.Tx) error{
		"users": func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO users (id, oidc_issuer, oidc_subject, invitation_id, version, schema_version)
				VALUES ($1, 'https://issuer.example', $2, $3, 1, 1)`, uuid.New(), uuid.NewString(), uuid.New())

			return err
		},
		"user_identities": func(ctx context.Context, tx pgx.Tx) error {
			// The identity lookup row refers to its User.
			user := uuid.New()
			_, err := tx.Exec(ctx, `
				WITH u AS (INSERT INTO users (id, oidc_issuer, oidc_subject, invitation_id, version, schema_version)
				           VALUES ($1, 'https://issuer.example', $2, $1, 1, 1) RETURNING id)
				INSERT INTO user_identities (oidc_issuer, oidc_subject, user_id)
				SELECT 'https://issuer.example', $2, id FROM u`, user, uuid.NewString())

			return err
		},
		"realms": func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO realms (realm_id, created_at) VALUES ($1, now())`, uuid.New())

			return err
		},
	} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()

			databasetest.AssertInstanceScopeOnly(t, databasetest.New(t), table, insert)
		})
	}
}

// inScope runs fn in a committed transaction on url with app.realm_id and
// app.household_id set to realm and household (uuid.Nil leaves one empty).
func inScope(t *testing.T, url string, realm, household uuid.UUID, fn func(pgx.Tx)) {
	t.Helper()

	ctx := context.Background()

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)

	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // after commit

	if _, err := tx.Exec(ctx, "SELECT set_config('app.realm_id', $1, true), set_config('app.household_id', $2, true)",
		setting(realm), setting(household)); err != nil {
		t.Fatal(err)
	}

	// A savepoint, so an expected error leaves the transaction usable.
	if _, err := tx.Exec(ctx, "SAVEPOINT probe"); err != nil {
		t.Fatal(err)
	}

	fn(tx)

	_, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT probe")
	_ = tx.Commit(ctx)
}

func setting(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}

	return id.String()
}

func insertEvent(t *testing.T, tx pgx.Tx, realm, household uuid.UUID) {
	t.Helper()

	if err := tryInsertEvent(tx, realm, household); err != nil {
		t.Fatalf("insert event: %v", err)
	}

	if _, err := tx.Exec(context.Background(), "RELEASE SAVEPOINT probe; SAVEPOINT probe"); err != nil {
		t.Fatal(err)
	}
}

// tryInsertEvent inserts an event in a savepoint of its own, rolled back
// when it fails, so the transaction stays usable.
func tryInsertEvent(tx pgx.Tx, realm, household uuid.UUID) error {
	ctx := context.Background()

	if _, err := tx.Exec(ctx, "SAVEPOINT attempt"); err != nil {
		return err
	}

	_, err := tx.Exec(ctx, `
		INSERT INTO event_store (id, source, type, subject, time, datacontenttype, realmid, householdid, streamtype, streamversion, data)
		VALUES ($1, '/test', 'io.walletaccountant.test.thing.happened.v1', $2, now(), 'application/json', $3, $4, 'test.thing', 1, '{}')`,
		uuid.New(), uuid.New(), nullable(realm), nullable(household))
	if err != nil {
		_, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT attempt")

		return err
	}

	_, err = tx.Exec(ctx, "RELEASE SAVEPOINT attempt")

	return err
}

func nullable(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}

	return &id
}

func mustBeRefused(t *testing.T, err error, what string) {
	t.Helper()

	if err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Errorf("%s: err = %v, want a row-level security violation", what, err)
	}
}

func countEvents(t *testing.T, tx pgx.Tx) int {
	t.Helper()

	var n int
	if err := tx.QueryRow(context.Background(), "SELECT count(*) FROM event_store").Scan(&n); err != nil {
		t.Fatalf("count events: %v", err)
	}

	return n
}
