package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// ErrNotificationNotFound is returned for a Notification that is not one
// of the Household's.
var ErrNotificationNotFound = errors.New("notification not found")

// Notification is a Notification as one member sees it. Fields of other
// kinds are zero.
type Notification struct {
	ID                  uuid.UUID
	Kind                domain.NotificationKind
	StatementImportID   uuid.UUID
	ConnectionID        uuid.UUID
	AccountID           uuid.UUID
	SuspectedDuplicates int
	// Member is who joined, left or was removed, and RemovedBy who removed
	// them, with their current display names.
	Member    UserRef
	RemovedBy UserRef
	// PromotedBy, DemotedBy and RevokedBy are the Operators who promoted
	// or demoted the member, or revoked their Admission, in a Realm
	// Notification.
	PromotedBy UserRef
	DemotedBy  UserRef
	RevokedBy  UserRef
	// Missing is the Overdue Occurrence of a "missing payment" one.
	Missing  *domain.MissingOccurrence
	RaisedAt time.Time
	// Read is whether the member has marked it read.
	Read bool
}

// NotificationReader reads the Notification folds.
type NotificationReader interface {
	// NotificationsFor lists the Notifications of the Household the
	// transaction is set to, newest first, each read or not by user. A
	// transaction set to a Realm and no Household lists the Realm's.
	NotificationsFor(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) ([]Notification, error)
	// NotificationFor returns one of them, false when the Household has no
	// such Notification.
	NotificationFor(ctx context.Context, tx *eventstore.Tx, user, id uuid.UUID) (Notification, bool, error)
}

// Notifications lists a Household's Notifications and marks them read.
type Notifications struct {
	households    *Households
	notifications NotificationAggregate
	reader        NotificationReader
}

// NewNotifications returns the Notifications service.
func NewNotifications(households *Households, notifications NotificationAggregate, reader NotificationReader) *Notifications {
	return &Notifications{households: households, notifications: notifications, reader: reader}
}

// List returns the Household's Notifications, newest first, with the
// caller's read state.
func (n *Notifications) List(ctx context.Context, household uuid.UUID) ([]Notification, error) {
	var list []Notification

	err := n.households.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) error {
		var err error
		list, err = n.reader.NotificationsFor(ctx, tx, user)

		return err //nolint:wrapcheck // the adapter's error
	})
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}

	return list, nil
}

// MarkRead marks the Notification read for the caller only.
func (n *Notifications) MarkRead(ctx context.Context, household, notification uuid.UUID) (Notification, error) {
	var read Notification

	err := n.households.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) error {
		var err error
		read, err = n.markRead(ctx, tx, user, notification)

		return err
	})
	if err != nil {
		return Notification{}, fmt.Errorf("mark notification %s read: %w", notification, err)
	}

	return read, nil
}

// ListRealm returns the Notifications of the Realm the request names,
// newest first, with the caller's read state, for one of its Operators. A
// caller who isn't one gets ErrOperatorRequired.
func (n *Notifications) ListRealm(ctx context.Context, id authn.Identity) ([]Notification, error) {
	var list []Notification

	err := n.access().asOperator(ctx, id, func(ctx context.Context, tx *eventstore.Tx, _, operator uuid.UUID) error {
		var err error
		list, err = n.reader.NotificationsFor(ctx, tx, operator)

		return err //nolint:wrapcheck // the adapter's error
	})
	if err != nil {
		return nil, fmt.Errorf("list realm notifications: %w", err)
	}

	return list, nil
}

// MarkRealmRead marks the Realm Notification read for the calling Operator
// only.
func (n *Notifications) MarkRealmRead(ctx context.Context, id authn.Identity, notification uuid.UUID,
) (Notification, error) {
	var read Notification

	err := n.access().asOperator(ctx, id, func(ctx context.Context, tx *eventstore.Tx, _, operator uuid.UUID) error {
		var err error
		read, err = n.markRead(ctx, tx, operator, notification)

		return err
	})
	if err != nil {
		return Notification{}, fmt.Errorf("mark realm notification %s read: %w", notification, err)
	}

	return read, nil
}

func (n *Notifications) access() realmAccess {
	h := n.households

	return realmAccess{store: h.store, users: h.users, realms: h.realms}
}

// markRead marks the Notification of the transaction's Household, or of
// its Realm when it is set to no Household, read for user, and reads it
// back.
func (n *Notifications) markRead(ctx context.Context, tx *eventstore.Tx, user, notification uuid.UUID,
) (Notification, error) {
	_, err := n.notifications.Execute(ctx, tx, notification, domain.MarkNotificationRead{UserID: user})
	if errors.Is(err, domain.ErrNotificationNotRaised) {
		return Notification{}, ErrNotificationNotFound
	}

	if err != nil {
		return Notification{}, err //nolint:wrapcheck // already wrapped by the runtime
	}

	// Read back, so the response names its Users as the list does.
	read, found, err := n.reader.NotificationFor(ctx, tx, user, notification)
	if err == nil && !found {
		err = ErrNotificationNotFound
	}

	return read, err
}

// SuspectedDuplicatesFound is a Statement import that brought Suspected
// duplicates, as the Household is told about it.
type SuspectedDuplicatesFound struct {
	StatementImportID   uuid.UUID
	ConnectionID        uuid.UUID
	AccountID           uuid.UUID
	SuspectedDuplicates int
}

// NotificationRaiser raises Notifications from deferred event handlers
// (ADR-0013).
type NotificationRaiser struct {
	notifications NotificationAggregate
}

// NewNotificationRaiser returns the NotificationRaiser.
func NewNotificationRaiser(notifications NotificationAggregate) NotificationRaiser {
	return NotificationRaiser{notifications: notifications}
}

// RaiseSuspectedDuplicatesFound raises a "suspected duplicates found"
// Notification linking to the Statement import, in tx, which is set to the
// import's Household.
func (r NotificationRaiser) RaiseSuspectedDuplicatesFound(ctx context.Context, tx *eventstore.Tx, found SuspectedDuplicatesFound) error {
	id, err := sharedkernel.NewID()
	if err != nil {
		return err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	_, err = r.notifications.Execute(ctx, tx, id, domain.RaiseSuspectedDuplicatesFound{
		StatementImportID:   found.StatementImportID,
		ConnectionID:        found.ConnectionID,
		AccountID:           found.AccountID,
		SuspectedDuplicates: found.SuspectedDuplicates,
	})
	if err != nil {
		return fmt.Errorf("raise suspected duplicates found for statement import %s: %w", found.StatementImportID, err)
	}

	return nil
}

// MissingPayment is an Overdue Occurrence of a Scheduled transaction with no
// suggested Match, as the Household is told about it: its Scheduled
// transaction and date, the Account, the amount expected on it in the
// Account's currency, and the Scheduled transaction's name.
type MissingPayment struct {
	ScheduledTransactionID uuid.UUID
	OccurrenceDate         time.Time
	AccountID              uuid.UUID
	ExpectedAmount         sharedkernel.Decimal
	Currency               string
	Name                   string
}

// missingPaymentStreams is the namespace of the "missing payment"
// Notifications' stream IDs.
var missingPaymentStreams = uuid.MustParse("019aeb51-3c7d-7f40-8e2a-5b9d1c6f0a37")

// MissingPaymentNotificationID is the ID of the "missing payment"
// Notification about an Occurrence: a name-based UUID (v5) of its Scheduled
// transaction's ID and its date, so an Occurrence raises one at most.
func MissingPaymentNotificationID(scheduledTransaction uuid.UUID, date time.Time) uuid.UUID {
	return uuid.NewSHA1(missingPaymentStreams,
		append(scheduledTransaction[:], []byte(date.UTC().Format(time.DateOnly))...))
}

// RaiseMissingPayment raises the "missing payment" Notification about an
// Overdue Occurrence, in tx, which is set to its Household. It reports
// false, and records nothing, when the Occurrence already raised one, even
// if it was Matched or Skipped since and is Overdue again.
func (r NotificationRaiser) RaiseMissingPayment(ctx context.Context, tx *eventstore.Tx, missing MissingPayment,
) (bool, error) {
	date := missing.OccurrenceDate.UTC()

	_, err := r.notifications.Execute(ctx, tx, MissingPaymentNotificationID(missing.ScheduledTransactionID, date),
		domain.RaiseMissingPayment{
			AccountID: missing.AccountID,
			Occurrence: domain.MissingOccurrence{
				ScheduledTransactionID: missing.ScheduledTransactionID,
				OccurrenceDate:         time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC),
				ExpectedAmount:         missing.ExpectedAmount,
				Currency:               missing.Currency,
				Name:                   missing.Name,
			},
		})

	switch {
	case errors.Is(err, domain.ErrNotificationAlreadyRaised):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("raise missing payment for scheduled transaction %s on %s: %w",
			missing.ScheduledTransactionID, date.Format(time.DateOnly), err)
	default:
		return true, nil
	}
}

// MembershipNotificationIn reads a Household event and returns the
// Notification it raises (join-household spec, "Households:
// Notifications"): a member who joined through an Invitation, so not the
// creator of a new Household; a member who left, when the event's actor is
// the member; and otherwise a member the actor removed. It reports false for
// any other event.
func MembershipNotificationIn(ev eventstore.CloudEvent) (domain.NotificationCommand, bool, error) {
	switch ev.Type {
	case HouseholdMemberAddedType:
		var added domain.HouseholdMemberAdded
		if err := json.Unmarshal(ev.Data, &added); err != nil {
			return nil, false, fmt.Errorf("read %s %s: %w", ev.Type, ev.ID, err)
		}

		if added.InvitationID == uuid.Nil {
			return nil, false, nil
		}

		return domain.RaiseMemberJoined{MemberID: added.UserID}, true, nil
	case HouseholdMemberRemovedType:
		var removed domain.HouseholdMemberRemoved
		if err := json.Unmarshal(ev.Data, &removed); err != nil {
			return nil, false, fmt.Errorf("read %s %s: %w", ev.Type, ev.ID, err)
		}

		if ev.ActorID == removed.UserID {
			return domain.RaiseMemberLeft{MemberID: removed.UserID}, true, nil
		}

		return domain.RaiseMemberRemoved{MemberID: removed.UserID, RemovedBy: ev.ActorID}, true, nil
	default:
		return nil, false, nil
	}
}

// RaiseMembershipNotification raises the Notification a Household event
// brings, if any (MembershipNotificationIn), in tx, which is set to the
// event's Household.
func (r NotificationRaiser) RaiseMembershipNotification(ctx context.Context, tx *eventstore.Tx, ev eventstore.CloudEvent) error {
	raise, ok, err := MembershipNotificationIn(ev)
	if err != nil || !ok {
		return err
	}

	id, err := sharedkernel.NewID()
	if err != nil {
		return err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	if _, err := r.notifications.Execute(ctx, tx, id, raise); err != nil {
		return fmt.Errorf("raise notification for %s %s: %w", ev.Type, ev.ID, err)
	}

	return nil
}
