package eventstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrVersionConflict means another transaction changed a stream after this
// one loaded it. Store.InTx retries the transaction when fn returns it.
var ErrVersionConflict = errors.New("stream version conflict")

const defaultMaxAttempts = 5

// Store runs commands in database transactions as wa_app, under row-level
// security (ADR-0014).
type Store struct {
	pool        *pgxpool.Pool
	now         func() time.Time
	maxAttempts int
}

// Option configures a Store.
type Option func(*Store)

// WithClock replaces time.Now for stamping events.
func WithClock(now func() time.Time) Option { return func(s *Store) { s.now = now } }

// WithMaxAttempts sets how often a transaction is tried before a version
// conflict is returned (default 5).
func WithMaxAttempts(n int) Option { return func(s *Store) { s.maxAttempts = n } }

// NewStore returns a Store using pool, which connects as wa_app.
func NewStore(pool *pgxpool.Pool, opts ...Option) *Store {
	s := &Store{pool: pool, now: time.Now, maxAttempts: defaultMaxAttempts}
	for _, o := range opts {
		o(s)
	}

	return s
}

// Scope is who and what a transaction acts for. The scopes nest (ADR-0030):
// a zero RealmID and HouseholdID is instance scope, a RealmID alone is Realm
// scope, and both are Household scope. A HouseholdID needs its RealmID.
type Scope struct {
	RealmID       uuid.UUID
	HouseholdID   uuid.UUID
	ActorID       uuid.UUID
	CorrelationID uuid.UUID
	CausationID   uuid.UUID
}

// Tx is a database transaction of the Store. Repositories and fold stores
// query through its embedded pgx.Tx.
type Tx struct {
	pgx.Tx

	scope Scope
	now   func() time.Time
}

// RealmID returns the Realm the transaction is scoped to, or uuid.Nil in
// instance scope.
func (t *Tx) RealmID() uuid.UUID { return t.scope.RealmID }

// HouseholdID returns the Household the transaction is scoped to, or
// uuid.Nil in instance or Realm scope.
func (t *Tx) HouseholdID() uuid.UUID { return t.scope.HouseholdID }

// SetRealm switches the transaction to Realm scope, or to instance scope for
// uuid.Nil, leaving any Household: a command that spans scopes writes its
// instance-level events first, then sets the Realm, then the Household
// (ADR-0030).
func (t *Tx) SetRealm(ctx context.Context, realm uuid.UUID) error {
	return t.setScope(ctx, realm, uuid.Nil)
}

// SetHousehold switches the transaction to a Household of the Realm it is
// set to, or back to Realm scope for uuid.Nil, as a request does once it
// has resolved its User and Admission.
func (t *Tx) SetHousehold(ctx context.Context, household uuid.UUID) error {
	if household != uuid.Nil && t.scope.RealmID == uuid.Nil {
		return ErrNoRealm
	}

	return t.setScope(ctx, t.scope.RealmID, household)
}

// ErrNoRealm is returned for setting a Household while no Realm is set:
// every Household belongs to a Realm.
var ErrNoRealm = errors.New("a household needs its realm set")

func (t *Tx) setScope(ctx context.Context, realm, household uuid.UUID) error {
	if err := setScope(ctx, t.Tx, realm, household); err != nil {
		return err
	}

	t.scope.RealmID, t.scope.HouseholdID = realm, household

	return nil
}

// Now returns the current time on the Store's clock, the one that stamps
// the transaction's events, for a command that depends on the day it is
// given.
func (t *Tx) Now() time.Time { return t.now().UTC() }

// SetActor names the User the transaction's events are recorded for, as a
// request does once it has resolved its User.
func (t *Tx) SetActor(user uuid.UUID) { t.scope.ActorID = user }

// HandlerTx lets a deferred handler run commands in the transaction it was
// given for cause, which forwarding has already set to cause's Realm and
// Household. The events it records belong to them, are caused by cause, keep
// its correlation, and carry the trace of ctx. They have no actor: no User
// asked for them.
func HandlerTx(tx pgx.Tx, cause CloudEvent) *Tx {
	correlation := cause.CorrelationID
	if correlation == uuid.Nil {
		correlation = cause.ID
	}

	return &Tx{Tx: tx, now: time.Now, scope: Scope{
		RealmID:       cause.RealmID,
		HouseholdID:   cause.HouseholdID,
		CorrelationID: correlation,
		CausationID:   cause.ID,
	}}
}

// SetScope sets the row-level security settings of tx, app.realm_id and
// app.household_id, for the rest of the transaction; uuid.Nil leaves one
// empty (ADR-0014, ADR-0030). Forwarding and the idempotency middleware use
// it on transactions of their own.
func SetScope(ctx context.Context, tx pgx.Tx, realm, household uuid.UUID) error {
	return setScope(ctx, tx, realm, household)
}

func setScope(ctx context.Context, tx pgx.Tx, realm, household uuid.UUID) error {
	if _, err := tx.Exec(ctx, `SELECT set_config('app.realm_id', $1, true), set_config('app.household_id', $2, true)`,
		setting(realm), setting(household)); err != nil {
		return fmt.Errorf("set scope: %w", err)
	}

	return nil
}

func setting(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}

	return id.String()
}

// InTx runs fn in one transaction scoped to scope and commits it. When fn
// (or the commit) reports a version conflict, the whole transaction is
// rolled back and fn runs again, up to the Store's maximum attempts.
func (s *Store) InTx(ctx context.Context, scope Scope, fn func(ctx context.Context, tx *Tx) error) error {
	var err error

	for range s.maxAttempts {
		err = s.attempt(ctx, scope, fn)
		if !errors.Is(err, ErrVersionConflict) {
			return err
		}
	}

	return err
}

func (s *Store) attempt(ctx context.Context, scope Scope, fn func(ctx context.Context, tx *Tx) error) error {
	pgtx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}

	defer pgtx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck // a no-op after commit

	if scope.HouseholdID != uuid.Nil && scope.RealmID == uuid.Nil {
		return ErrNoRealm
	}

	if err := setScope(ctx, pgtx, scope.RealmID, scope.HouseholdID); err != nil {
		return err
	}

	if err := fn(ctx, &Tx{Tx: pgtx, scope: scope, now: s.now}); err != nil {
		return asConflict(err)
	}

	if err := pgtx.Commit(ctx); err != nil {
		return asConflict(fmt.Errorf("commit: %w", err))
	}

	return nil
}

// asConflict maps a unique violation of a stream version to
// ErrVersionConflict, so it is retried and never leaked: the constraint spans
// Households that row-level security hides from each other. A deadlock is
// one too: commands that each write several streams, such as a Rule applied
// to many Transactions and a Transaction recategorised meanwhile, both
// append to an Account's stream in no order they can agree on, and
// PostgreSQL ends one of them; it is retried like any other conflict.
func asConflict(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}

	switch {
	case pgErr.Code == "23505" && pgErr.ConstraintName == "event_store_stream_version_key",
		pgErr.Code == "40P01":
		return fmt.Errorf("%w: %s", ErrVersionConflict, pgErr.Message)
	default:
		return err
	}
}
