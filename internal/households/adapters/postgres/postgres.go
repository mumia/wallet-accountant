// Package postgres is the Households PostgreSQL adapter: the fold stores of
// the Realm, Admission, Invitation, User, Household and Notification
// aggregates, with their lookup rows, and the lookups the application reads
// them by. Users, every code lookup row and the Realm registry are in
// instance scope (ADR-0017, ADR-0030); a Realm's bootstrap Invitation, its
// Admissions and Operators in that Realm's scope; an Invitation to a
// Household in that Household's scope.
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
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// InvitationFolds stores Invitation folds and their code lookup rows. The
// transaction's scope says which: in Realm scope, a Realm-level Invitation,
// such as the Realm's bootstrap Invitation or an Operator's Invitation to
// the Realm alone, in invitations; set to a
// Household, an Invitation to that Household in household_invitations.
// Either way its code lookup row is in instance scope.
type InvitationFolds struct{}

var _ eventstore.FoldStore[domain.InvitationState] = InvitationFolds{}

// Load implements eventstore.FoldStore.
func (InvitationFolds) Load(ctx context.Context, tx *eventstore.Tx, id uuid.UUID) (eventstore.Fold[domain.InvitationState], bool, error) {
	if tx.HouseholdID() != uuid.Nil {
		return loadHouseholdInvitation(ctx, tx, id)
	}

	var (
		f          eventstore.Fold[domain.InvitationState]
		redeemedBy *uuid.UUID
		redeemedAt *time.Time
		issuedBy   *uuid.UUID
		issuedAt   *time.Time
		revokedAt  *time.Time
		claimedAt  *time.Time
	)

	err := tx.QueryRow(ctx, `SELECT kind, code_hash, expires_at, redeemed_by, redeemed_at, issued_by, issued_at,
		revoked_at, COALESCE(claimed_issuer, ''), COALESCE(claimed_subject, ''), claimed_at, superseded_claims,
		version, schema_version
		FROM invitations WHERE realm_id = $1 AND id = $2`, tx.RealmID(), id).
		Scan(&f.State.Kind, &f.State.CodeHash, &f.State.ExpiresAt, &redeemedBy, &redeemedAt, &issuedBy, &issuedAt,
			&revokedAt, &f.State.ClaimedIssuer, &f.State.ClaimedSubject, &claimedAt, &f.State.SupersededClaims,
			&f.Version, &f.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.InvitationState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.InvitationState]{}, false, fmt.Errorf("load invitation: %w", err)
	}

	f.State.Issued, f.State.RealmID = true, tx.RealmID()

	if redeemedBy != nil {
		f.State.RedeemedBy = *redeemedBy
	}

	if redeemedAt != nil {
		f.State.RedeemedAt = *redeemedAt
	}

	if issuedBy != nil {
		f.State.IssuedBy = *issuedBy
	}

	if issuedAt != nil {
		f.State.IssuedAt = *issuedAt
	}

	if revokedAt != nil {
		f.State.RevokedAt = *revokedAt
	}

	if claimedAt != nil {
		f.State.ClaimedAt = *claimedAt
	}

	return f, true, nil
}

// Save implements eventstore.FoldStore. The code lookup row is replaced, so
// a reissued Invitation is found only by its new code.
func (InvitationFolds) Save(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, f eventstore.Fold[domain.InvitationState], expected int64) error {
	if tx.HouseholdID() != uuid.Nil {
		return saveHouseholdInvitation(ctx, tx, id, f, expected)
	}

	s := f.State
	realm := tx.RealmID()

	if realm == uuid.Nil || s.RealmID != realm {
		return fmt.Errorf("save invitation %s: %w", id, errWrongRealm)
	}

	var redeemedBy *uuid.UUID
	if s.Redeemed() {
		redeemedBy = &s.RedeemedBy
	}

	var redeemedAt *time.Time
	if !s.RedeemedAt.IsZero() {
		redeemedAt = &s.RedeemedAt
	}

	var issuedBy *uuid.UUID
	if s.IssuedBy != uuid.Nil {
		issuedBy = &s.IssuedBy
	}

	var issuedAt *time.Time
	if !s.IssuedAt.IsZero() {
		issuedAt = &s.IssuedAt
	}

	var revokedAt *time.Time
	if s.Revoked() {
		revokedAt = &s.RevokedAt
	}

	var claimedAt *time.Time
	if !s.ClaimedAt.IsZero() {
		claimedAt = &s.ClaimedAt
	}

	// NULL can't be stored: none is an empty list.
	superseded := s.SupersededClaims
	if superseded == nil {
		superseded = []domain.Claim{}
	}

	args := []any{
		id, s.Kind, s.CodeHash, s.ExpiresAt, redeemedBy, redeemedAt, f.Version, f.SchemaVersion, realm,
		issuedBy, issuedAt, revokedAt, nullText(s.ClaimedIssuer), nullText(s.ClaimedSubject), claimedAt, superseded,
	}
	q := `INSERT INTO invitations (id, kind, code_hash, expires_at, redeemed_by, redeemed_at, version, schema_version,
	      realm_id, issued_by, issued_at, revoked_at, claimed_issuer, claimed_subject, claimed_at, superseded_claims)
	      VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16) ON CONFLICT (id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE invitations SET kind = $2, code_hash = $3, expires_at = $4, redeemed_by = $5, redeemed_at = $6,
		     version = $7, schema_version = $8, issued_by = $10, issued_at = $11, revoked_at = $12,
		     claimed_issuer = $13, claimed_subject = $14, claimed_at = $15, superseded_claims = $16
		     WHERE id = $1 AND realm_id = $9 AND version = $17`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save invitation: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	return inInstanceScope(ctx, tx, func() error {
		return saveInvitationCode(ctx, tx, id, s, realm, nil)
	})
}

// saveInvitationCode replaces the Invitation's lookup row, which its code
// leads to, and the identity that claimed it, if any. It also marks an
// Invitation with unsettled claims, which the households.unused-identities
// sweep looks for. The transaction must be in instance scope. realm is the
// Realm the Invitation admits to, and household its Household, nil for a
// Realm-level Invitation.
func saveInvitationCode(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, s domain.InvitationState, realm uuid.UUID,
	household *uuid.UUID,
) error {
	if _, err := tx.Exec(ctx, `DELETE FROM invitation_codes WHERE invitation_id = $1`, id); err != nil {
		return fmt.Errorf("replace invitation code: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO invitation_codes (code_hash, invitation_id, realm_id, household_id,
		claimed_issuer, claimed_subject, has_unsettled_claims)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, s.CodeHash, id, realm, household, nullText(s.ClaimedIssuer),
		nullText(s.ClaimedSubject), len(s.UnsettledClaims()) > 0); err != nil {
		return fmt.Errorf("save invitation code: %w", err)
	}

	return nil
}

func loadHouseholdInvitation(ctx context.Context, tx *eventstore.Tx, id uuid.UUID) (eventstore.Fold[domain.InvitationState], bool, error) {
	var (
		f          eventstore.Fold[domain.InvitationState]
		redeemedBy *uuid.UUID
		redeemedAt *time.Time
		revokedAt  *time.Time
		claimedAt  *time.Time
	)

	err := tx.QueryRow(ctx, `SELECT code_hash, issued_by, issued_at, expires_at, redeemed_by, redeemed_at, revoked_at,
		COALESCE(claimed_issuer, ''), COALESCE(claimed_subject, ''), claimed_at, version, schema_version
		FROM household_invitations WHERE household_id = $1 AND id = $2`, tx.HouseholdID(), id).
		Scan(&f.State.CodeHash, &f.State.IssuedBy, &f.State.IssuedAt, &f.State.ExpiresAt, &redeemedBy, &redeemedAt,
			&revokedAt, &f.State.ClaimedIssuer, &f.State.ClaimedSubject, &claimedAt, &f.Version, &f.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.InvitationState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.InvitationState]{}, false, fmt.Errorf("load household invitation: %w", err)
	}

	f.State.Issued, f.State.Kind, f.State.RealmID, f.State.HouseholdID = true, domain.KindHousehold, tx.RealmID(), tx.HouseholdID()

	if redeemedBy != nil {
		f.State.RedeemedBy = *redeemedBy
	}

	if redeemedAt != nil {
		f.State.RedeemedAt = *redeemedAt
	}

	if revokedAt != nil {
		f.State.RevokedAt = *revokedAt
	}

	if claimedAt != nil {
		f.State.ClaimedAt = *claimedAt
	}

	return f, true, nil
}

// saveHouseholdInvitation writes the Household's row, then switches to
// instance scope for the code lookup row, and back.
func saveHouseholdInvitation(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, f eventstore.Fold[domain.InvitationState],
	expected int64,
) error {
	household := tx.HouseholdID()
	s := f.State

	if s.HouseholdID != household {
		return fmt.Errorf("save invitation %s: %w", id, errWrongHousehold)
	}

	var redeemedBy *uuid.UUID
	if s.Redeemed() {
		redeemedBy = &s.RedeemedBy
	}

	var redeemedAt *time.Time
	if !s.RedeemedAt.IsZero() {
		redeemedAt = &s.RedeemedAt
	}

	var revokedAt *time.Time
	if s.Revoked() {
		revokedAt = &s.RevokedAt
	}

	var claimedAt *time.Time
	if !s.ClaimedAt.IsZero() {
		claimedAt = &s.ClaimedAt
	}

	args := []any{
		household, id, s.CodeHash, s.IssuedBy, s.IssuedAt, s.ExpiresAt, redeemedBy, redeemedAt,
		f.Version, f.SchemaVersion, revokedAt, nullText(s.ClaimedIssuer), nullText(s.ClaimedSubject), claimedAt,
	}
	q := `INSERT INTO household_invitations (household_id, id, code_hash, issued_by, issued_at, expires_at,
	      redeemed_by, redeemed_at, version, schema_version, revoked_at, claimed_issuer, claimed_subject,
	      claimed_at)
	      VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) ON CONFLICT (id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE household_invitations SET code_hash = $3, issued_by = $4, issued_at = $5, expires_at = $6,
		     redeemed_by = $7, redeemed_at = $8, version = $9, schema_version = $10, revoked_at = $11,
		     claimed_issuer = $12, claimed_subject = $13, claimed_at = $14
		     WHERE household_id = $1 AND id = $2 AND version = $15`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save household invitation: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	realm := tx.RealmID()

	return inInstanceScope(ctx, tx, func() error {
		return saveInvitationCode(ctx, tx, id, s, realm, &household)
	})
}

// UserFolds stores User folds and their identity lookup rows.
type UserFolds struct{}

var _ eventstore.FoldStore[domain.UserState] = UserFolds{}

// Load implements eventstore.FoldStore.
func (UserFolds) Load(ctx context.Context, tx *eventstore.Tx, id uuid.UUID) (eventstore.Fold[domain.UserState], bool, error) {
	var f eventstore.Fold[domain.UserState]

	err := tx.QueryRow(ctx, `SELECT oidc_issuer, oidc_subject, invitation_id, COALESCE(display_name, ''), version,
		schema_version
		FROM users WHERE id = $1`, id).
		Scan(&f.State.Issuer, &f.State.Subject, &f.State.InvitationID, &f.State.DisplayName, &f.Version, &f.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.UserState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.UserState]{}, false, fmt.Errorf("load user: %w", err)
	}

	f.State.Registered = true

	return f, true, nil
}

// Save implements eventstore.FoldStore. The identity lookup row's primary
// key stops a second User for the same identity: Save then returns
// app.ErrAlreadyRegistered.
func (UserFolds) Save(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, f eventstore.Fold[domain.UserState], expected int64) error {
	s := f.State

	args := []any{id, s.Issuer, s.Subject, s.InvitationID, f.Version, f.SchemaVersion, nullText(s.DisplayName)}
	q := `INSERT INTO users (id, oidc_issuer, oidc_subject, invitation_id, version, schema_version, display_name)
	      VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE users SET oidc_issuer = $2, oidc_subject = $3, invitation_id = $4,
		     version = $5, schema_version = $6, display_name = $7 WHERE id = $1 AND version = $8`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save user: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	// Saving the same User's row again (a rebuild) changes nothing; another
	// User's row for the identity leaves no row affected.
	tag, err = tx.Exec(ctx, `INSERT INTO user_identities (oidc_issuer, oidc_subject, user_id) VALUES ($1, $2, $3)
		ON CONFLICT (oidc_issuer, oidc_subject) DO UPDATE SET user_id = EXCLUDED.user_id
		WHERE user_identities.user_id = EXCLUDED.user_id`, s.Issuer, s.Subject, id)
	if err != nil {
		return fmt.Errorf("save user identity: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return app.ErrAlreadyRegistered
	}

	return nil
}

// nullText stores an empty string, such as the display name of a User who
// has none, as NULL.
func nullText(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}

// Lookups implements app.Lookups.
type Lookups struct{}

var _ app.Lookups = Lookups{}

// InvitationByCode implements app.Lookups.
// The transaction must be in instance scope.
func (Lookups) InvitationByCode(ctx context.Context, tx *eventstore.Tx, hash domain.CodeHash) (app.InvitationCode, bool, error) {
	return findInvitation(tx.QueryRow(ctx,
		`SELECT invitation_id, realm_id, household_id FROM invitation_codes WHERE code_hash = $1`, hash))
}

// InvitationByClaim implements app.Lookups.
// The transaction must be in instance scope.
func (Lookups) InvitationByClaim(ctx context.Context, tx *eventstore.Tx, id authn.Identity) (app.InvitationCode, bool, error) {
	return findInvitation(tx.QueryRow(ctx, `SELECT invitation_id, realm_id, household_id FROM invitation_codes
		WHERE claimed_issuer = $1 AND claimed_subject = $2`, id.Issuer, id.Subject))
}

// WithUnsettledClaims implements app.Lookups.
// The transaction must be in instance scope.
func (Lookups) WithUnsettledClaims(ctx context.Context, tx *eventstore.Tx) ([]app.InvitationCode, error) {
	rows, err := tx.Query(ctx, `SELECT invitation_id, realm_id, household_id FROM invitation_codes
		WHERE has_unsettled_claims ORDER BY invitation_id`)
	if err != nil {
		return nil, fmt.Errorf("list unsettled claims: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.InvitationCode, error) {
		found, _, err := findInvitation(r)

		return found, err
	})
	if err != nil {
		return nil, fmt.Errorf("list unsettled claims: %w", err)
	}

	return list, nil
}

// findInvitation reads the lookup row of an Invitation, if there is one.
func findInvitation(row pgx.Row) (app.InvitationCode, bool, error) {
	var (
		found            app.InvitationCode
		realm, household *uuid.UUID
	)

	err := row.Scan(&found.InvitationID, &realm, &household)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.InvitationCode{}, false, nil
	}

	if err != nil {
		return app.InvitationCode{}, false, fmt.Errorf("find invitation: %w", err)
	}

	if realm != nil {
		found.RealmID = *realm
	}

	if household != nil {
		found.HouseholdID = *household
	}

	return found, true, nil
}

// UserByIdentity implements app.Lookups.
func (Lookups) UserByIdentity(ctx context.Context, tx *eventstore.Tx, id authn.Identity) (app.User, bool, error) {
	var u app.User

	err := tx.QueryRow(ctx, `SELECT u.id, COALESCE(u.display_name, '')
		FROM user_identities i JOIN users u ON u.id = i.user_id
		WHERE i.oidc_issuer = $1 AND i.oidc_subject = $2`, id.Issuer, id.Subject).
		Scan(&u.ID, &u.DisplayName)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.User{}, false, nil
	}

	if err != nil {
		return app.User{}, false, fmt.Errorf("find user by identity: %w", err)
	}

	return u, true, nil
}
