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

// realmLevel reports whether the transaction is set to a Realm and no
// Household, where Notifications are the Realm's (ADR-0030).
func realmLevel(tx *eventstore.Tx) bool {
	return tx.RealmID() != uuid.Nil && tx.HouseholdID() == uuid.Nil
}

// realmNotificationColumns are the columns realmNotificationRow scans.
const realmNotificationColumns = `n.kind, n.member_id, n.promoted_by, n.demoted_by, n.revoked_by, n.raised_at`

// realmNotificationRow scans a realm_notifications row, whose columns of
// other kinds are NULL.
type realmNotificationRow struct {
	kind                  domain.NotificationKind
	member                uuid.UUID
	promotedBy, demotedBy *uuid.UUID
	revokedBy             *uuid.UUID
	raisedAt              time.Time
}

func (r *realmNotificationRow) targets() []any {
	return []any{&r.kind, &r.member, &r.promotedBy, &r.demotedBy, &r.revokedBy, &r.raisedAt}
}

func (r *realmNotificationRow) state() domain.NotificationState {
	return domain.NotificationState{
		Raised:     true,
		Kind:       r.kind,
		MemberID:   r.member,
		PromotedBy: derefID(r.promotedBy),
		DemotedBy:  derefID(r.demotedBy),
		RevokedBy:  derefID(r.revokedBy),
		RaisedAt:   r.raisedAt.UTC(),
	}
}

func loadRealmNotification(ctx context.Context, tx *eventstore.Tx, id uuid.UUID,
) (eventstore.Fold[domain.NotificationState], bool, error) {
	var (
		f   eventstore.Fold[domain.NotificationState]
		row realmNotificationRow
	)

	err := tx.QueryRow(ctx, `SELECT `+realmNotificationColumns+`, n.version, n.schema_version
		FROM realm_notifications n WHERE n.realm_id = $1 AND n.notification_id = $2`, tx.RealmID(), id).
		Scan(append(row.targets(), &f.Version, &f.SchemaVersion)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventstore.Fold[domain.NotificationState]{}, false, nil
	}

	if err != nil {
		return eventstore.Fold[domain.NotificationState]{}, false, fmt.Errorf("load realm notification: %w", err)
	}

	f.State = row.state()

	rows, err := tx.Query(ctx, `SELECT user_id FROM realm_notification_reads
		WHERE realm_id = $1 AND notification_id = $2 ORDER BY user_id`, tx.RealmID(), id)
	if err != nil {
		return eventstore.Fold[domain.NotificationState]{}, false, fmt.Errorf("load realm notification reads: %w", err)
	}

	f.State.ReadBy, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return eventstore.Fold[domain.NotificationState]{}, false, fmt.Errorf("load realm notification reads: %w", err)
	}

	return f, true, nil
}

func saveRealmNotification(ctx context.Context, tx *eventstore.Tx, id uuid.UUID,
	f eventstore.Fold[domain.NotificationState], expected int64,
) error {
	s := f.State
	realm := tx.RealmID()

	args := []any{
		realm, id, string(s.Kind), s.MemberID, nullID(s.PromotedBy), nullID(s.DemotedBy), nullID(s.RevokedBy),
		s.RaisedAt, f.Version, f.SchemaVersion,
	}
	q := `INSERT INTO realm_notifications (realm_id, notification_id, kind, member_id, promoted_by, demoted_by,
	          revoked_by, raised_at, version, schema_version)
	      VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	      ON CONFLICT (notification_id) DO NOTHING`

	if expected != 0 {
		args = append(args, expected)
		q = `UPDATE realm_notifications SET kind = $3, member_id = $4, promoted_by = $5, demoted_by = $6,
		         revoked_by = $7, raised_at = $8, version = $9, schema_version = $10
		     WHERE realm_id = $1 AND notification_id = $2 AND version = $11`
	}

	tag, err := tx.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("save realm notification: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return eventstore.ErrVersionConflict
	}

	readBy := s.ReadBy
	if readBy == nil {
		readBy = []uuid.UUID{}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM realm_notification_reads
		WHERE realm_id = $1 AND notification_id = $2 AND NOT user_id = ANY($3)`, realm, id, readBy); err != nil {
		return fmt.Errorf("save realm notification reads: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO realm_notification_reads (realm_id, notification_id, user_id)
		SELECT $1, $2, unnest($3::uuid[]) ON CONFLICT DO NOTHING`, realm, id, readBy); err != nil {
		return fmt.Errorf("save realm notification reads: %w", err)
	}

	return nil
}

// realmNotifications reads the Realm's Notifications, each read or not by
// user, filtered and ordered by tail, as notifications does a Household's.
func realmNotifications(ctx context.Context, tx *eventstore.Tx, user uuid.UUID, tail string, args ...any,
) ([]app.Notification, error) {
	rows, err := tx.Query(ctx, `SELECT n.notification_id, `+realmNotificationColumns+`,
		       EXISTS (SELECT 1 FROM realm_notification_reads r
		               WHERE r.realm_id = n.realm_id AND r.notification_id = n.notification_id AND r.user_id = $2)
		FROM realm_notifications n WHERE n.realm_id = $1 `+tail, append([]any{tx.RealmID(), user}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("list realm notifications: %w", err)
	}

	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Notification, error) {
		var (
			id   uuid.UUID
			row  realmNotificationRow
			read bool
		)

		if err := r.Scan(append(append([]any{&id}, row.targets()...), &read)...); err != nil {
			return app.Notification{}, err //nolint:wrapcheck // wrapped below
		}

		s := row.state()

		return app.Notification{
			ID:         id,
			Kind:       s.Kind,
			Member:     app.UserRef{ID: s.MemberID},
			PromotedBy: app.UserRef{ID: s.PromotedBy},
			DemotedBy:  app.UserRef{ID: s.DemotedBy},
			RevokedBy:  app.UserRef{ID: s.RevokedBy},
			RaisedAt:   s.RaisedAt,
			Read:       read,
		}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("list realm notifications: %w", err)
	}

	if err := nameUsers(ctx, tx, list); err != nil {
		return nil, err
	}

	return list, nil
}
