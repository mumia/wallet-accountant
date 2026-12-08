package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// RealmFolds stores Realm folds in their Realm's scope, with an Operator row
// per Operator, and the Realm's row of the registry in instance scope
// (ADR-0030).
type RealmFolds struct{}

var _ eventstore.FoldStore[domain.RealmState] = RealmFolds{}

// Load implements eventstore.FoldStore. The transaction must be set to the
// Realm.
func (RealmFolds) Load(ctx context.Context, tx *eventstore.Tx, id uuid.UUID) (eventstore.Fold[domain.RealmState], bool, error) {
	var (
		f    eventstore.Fold[domain.RealmState]
		name *string
	)

	err := tx.QueryRow(ctx, `SELECT name, created_at, version, schema_version FROM realm_folds
		WHERE realm_id = $1 AND realm_id = $2`, tx.RealmID(), id).
		Scan(&name, &f.State.CreatedAt, &f.Version, &f.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.RealmState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.RealmState]{}, false, fmt.Errorf("load realm: %w", err)
	}

	f.State.Created, f.State.CreatedAt = true, f.State.CreatedAt.UTC()
	if name != nil {
		f.State.Name = *name
	}

	rows, err := tx.Query(ctx, `SELECT user_id, promoted_at FROM operators WHERE realm_id = $1
		ORDER BY promoted_at, user_id`, id)
	if err != nil {
		return eventstore.Fold[domain.RealmState]{}, false, fmt.Errorf("load operators: %w", err)
	}

	f.State.PromotedAt = map[uuid.UUID]time.Time{}

	var (
		user     uuid.UUID
		promoted time.Time
	)

	_, err = pgx.ForEachRow(rows, []any{&user, &promoted}, func() error {
		f.State.Operators = append(f.State.Operators, user)
		f.State.PromotedAt[user] = promoted.UTC()

		return nil
	})
	if err != nil {
		return eventstore.Fold[domain.RealmState]{}, false, fmt.Errorf("load operators: %w", err)
	}

	return f, true, nil
}

// Save implements eventstore.FoldStore. The transaction must be set to the
// Realm; it switches to instance scope only to write the registry row
// first, which the Realm's rows refer to, and back.
func (RealmFolds) Save(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, f eventstore.Fold[domain.RealmState],
	expected int64,
) error {
	if tx.RealmID() != id || tx.HouseholdID() != uuid.Nil {
		return fmt.Errorf("save realm %s: %w", id, errWrongRealm)
	}

	s := f.State
	name := optionalText(s.Name)

	err := inInstanceScope(ctx, tx, func() error {
		_, err := tx.Exec(ctx, `INSERT INTO realms (realm_id, name, created_at) VALUES ($1, $2, $3)
			ON CONFLICT (realm_id) DO UPDATE SET name = EXCLUDED.name`, id, name, s.CreatedAt)
		if err != nil {
			return fmt.Errorf("save realm registry: %w", err)
		}

		return nil
	})
	if err != nil {
		return err
	}

	args := []any{id, name, s.CreatedAt, f.Version, f.SchemaVersion}
	q := `INSERT INTO realm_folds (realm_id, name, created_at, version, schema_version)
	      VALUES ($1, $2, $3, $4, $5) ON CONFLICT (realm_id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE realm_folds SET name = $2, created_at = $3, version = $4, schema_version = $5
		     WHERE realm_id = $1 AND version = $6`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save realm: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	operators := s.Operators
	if operators == nil {
		operators = []uuid.UUID{}
	}

	promoted := make([]time.Time, len(operators))
	for i, o := range operators {
		promoted[i] = s.PromotedAt[o]
	}

	if _, err := tx.Exec(ctx, `DELETE FROM operators WHERE realm_id = $1 AND NOT user_id = ANY($2)`,
		id, operators); err != nil {
		return fmt.Errorf("save operators: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO operators (realm_id, user_id, promoted_at)
		SELECT $1, o.user_id, o.promoted_at FROM unnest($2::uuid[], $3::timestamptz[]) AS o (user_id, promoted_at)
		ON CONFLICT DO NOTHING`, id, operators, promoted); err != nil {
		return fmt.Errorf("save operators: %w", err)
	}

	return nil
}

// AdmissionFolds stores Admission folds in their Realm's scope. A revoked
// Admission keeps its row, with revoked_at set, so that granting it again
// continues its stream; every lookup of who is admitted leaves it out.
type AdmissionFolds struct{}

var _ eventstore.FoldStore[domain.AdmissionState] = AdmissionFolds{}

// Load implements eventstore.FoldStore. The transaction must be set to the
// Admission's Realm.
func (AdmissionFolds) Load(ctx context.Context, tx *eventstore.Tx, id uuid.UUID,
) (eventstore.Fold[domain.AdmissionState], bool, error) {
	var f eventstore.Fold[domain.AdmissionState]

	var revokedAt *time.Time

	err := tx.QueryRow(ctx, `SELECT user_id, granted_at, revoked_at, version, schema_version FROM admissions
		WHERE realm_id = $1 AND id = $2`, tx.RealmID(), id).
		Scan(&f.State.UserID, &f.State.GrantedAt, &revokedAt, &f.Version, &f.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.AdmissionState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.AdmissionState]{}, false, fmt.Errorf("load admission: %w", err)
	}

	f.State.Granted, f.State.GrantedAt = revokedAt == nil, f.State.GrantedAt.UTC()
	if revokedAt != nil {
		f.State.RevokedAt = revokedAt.UTC()
	}

	return f, true, nil
}

// Save implements eventstore.FoldStore. The transaction must be set to the
// Admission's Realm.
func (AdmissionFolds) Save(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, f eventstore.Fold[domain.AdmissionState],
	expected int64,
) error {
	realm := tx.RealmID()
	if realm == uuid.Nil {
		return fmt.Errorf("save admission %s: %w", id, errWrongRealm)
	}

	s := f.State

	var revokedAt *time.Time
	if !s.Granted {
		revokedAt = &s.RevokedAt
	}

	args := []any{realm, id, s.UserID, s.GrantedAt, revokedAt, f.Version, f.SchemaVersion}
	q := `INSERT INTO admissions (realm_id, id, user_id, granted_at, revoked_at, version, schema_version)
	      VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE admissions SET user_id = $3, granted_at = $4, revoked_at = $5, version = $6, schema_version = $7
		     WHERE realm_id = $1 AND id = $2 AND version = $8`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save admission: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	return nil
}

// RealmLookups implements app.RealmLookups.
type RealmLookups struct{}

var _ app.RealmLookups = RealmLookups{}

// AllRealms implements app.RealmLookups. Realm IDs are UUIDv7, so ordering
// by them is ordering by creation.
func (RealmLookups) AllRealms(ctx context.Context, tx *eventstore.Tx) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT realm_id FROM realms ORDER BY realm_id`)
	if err != nil {
		return nil, fmt.Errorf("list realms: %w", err)
	}

	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("list realms: %w", err)
	}

	return ids, nil
}

// Registry implements app.RealmLookups. Realm IDs are UUIDv7, so ordering
// by them is ordering by creation.
func (RealmLookups) Registry(ctx context.Context, tx *eventstore.Tx) ([]app.RegisteredRealm, error) {
	rows, err := tx.Query(ctx, `SELECT realm_id, COALESCE(name, ''), created_at FROM realms ORDER BY realm_id`)
	if err != nil {
		return nil, fmt.Errorf("list realm registry: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.RegisteredRealm, error) {
		var realm app.RegisteredRealm
		err := r.Scan(&realm.ID, &realm.Name, &realm.CreatedAt)
		realm.CreatedAt = realm.CreatedAt.UTC()

		return realm, err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return nil, fmt.Errorf("list realm registry: %w", err)
	}

	return list, nil
}

// IsAdmitted implements app.RealmLookups.
func (RealmLookups) IsAdmitted(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) (bool, error) {
	var admitted bool

	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM admissions
		WHERE realm_id = $1 AND user_id = $2 AND revoked_at IS NULL)`,
		tx.RealmID(), user).Scan(&admitted)
	if err != nil {
		return false, fmt.Errorf("check admission: %w", err)
	}

	return admitted, nil
}

// IsOperator implements app.RealmLookups.
func (RealmLookups) IsOperator(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) (bool, error) {
	var operator bool

	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM operators WHERE realm_id = $1 AND user_id = $2)`,
		tx.RealmID(), user).Scan(&operator)
	if err != nil {
		return false, fmt.Errorf("check operator: %w", err)
	}

	return operator, nil
}

// LockAdmission implements app.RealmLookups. It locks the Admission's row,
// which a revoked Admission keeps; a User never admitted has none to lock.
func (RealmLookups) LockAdmission(ctx context.Context, tx *eventstore.Tx, user uuid.UUID, mode app.LockMode) error {
	q := `SELECT 1 FROM admissions WHERE realm_id = $1 AND user_id = $2 FOR SHARE`
	if mode == app.LockExclusive {
		q = `SELECT 1 FROM admissions WHERE realm_id = $1 AND user_id = $2 FOR UPDATE`
	}

	if _, err := tx.Exec(ctx, q, tx.RealmID(), user); err != nil {
		return fmt.Errorf("lock admission: %w", err)
	}

	return nil
}

// AdmittedTo implements app.RealmLookups.
func (RealmLookups) AdmittedTo(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) (app.AdmittedRealm, bool, error) {
	var (
		got  app.AdmittedRealm
		name *string
	)

	err := tx.QueryRow(ctx, `SELECT r.realm_id, r.name, a.granted_at,
			EXISTS (SELECT 1 FROM operators o WHERE o.realm_id = a.realm_id AND o.user_id = a.user_id)
		FROM admissions a JOIN realm_folds r ON r.realm_id = a.realm_id
		WHERE a.realm_id = $1 AND a.user_id = $2 AND a.revoked_at IS NULL`, tx.RealmID(), user).
		Scan(&got.ID, &name, &got.AdmittedAt, &got.IsOperator)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.AdmittedRealm{}, false, nil
	}

	if err != nil {
		return app.AdmittedRealm{}, false, fmt.Errorf("read admission: %w", err)
	}

	if name != nil {
		got.Name = *name
	}

	got.AdmittedAt = got.AdmittedAt.UTC()

	return got, true, nil
}

// Admissions implements app.RealmLookups. Display names are read in
// instance scope, where the users are.
func (RealmLookups) Admissions(ctx context.Context, tx *eventstore.Tx) ([]app.Admission, error) {
	rows, err := tx.Query(ctx, `SELECT a.user_id, a.granted_at,
			EXISTS (SELECT 1 FROM operators o WHERE o.realm_id = a.realm_id AND o.user_id = a.user_id)
		FROM admissions a WHERE a.realm_id = $1 AND a.revoked_at IS NULL
		ORDER BY a.granted_at, a.user_id`, tx.RealmID())
	if err != nil {
		return nil, fmt.Errorf("list admissions: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Admission, error) {
		var a app.Admission
		err := r.Scan(&a.User.ID, &a.AdmittedAt, &a.IsOperator)
		a.AdmittedAt = a.AdmittedAt.UTC()

		return a, err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return nil, fmt.Errorf("list admissions: %w", err)
	}

	if len(list) == 0 {
		return list, nil
	}

	users := make([]uuid.UUID, len(list))
	for i, a := range list {
		users[i] = a.User.ID
	}

	var names map[uuid.UUID]string

	err = inInstanceScope(ctx, tx, func() error {
		names, err = displayNames(ctx, tx, users)

		return err
	})
	if err != nil {
		return nil, err
	}

	for i := range list {
		list[i].User.DisplayName = names[list[i].User.ID]
	}

	return list, nil
}

// optionalText stores an empty string as NULL.
func optionalText(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}
