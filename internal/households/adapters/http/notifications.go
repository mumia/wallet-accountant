package http

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/amount"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// NotificationHandler implements the Notification operations of
// oas.Handler.
type NotificationHandler struct {
	notifications *app.Notifications
}

// NewNotificationHandler returns the Notifications HTTP adapter.
func NewNotificationHandler(notifications *app.Notifications) *NotificationHandler {
	return &NotificationHandler{notifications: notifications}
}

// ListNotifications implements listNotifications.
func (h *NotificationHandler) ListNotifications(ctx context.Context, params oas.ListNotificationsParams) (oas.ListNotificationsRes, error) {
	list, err := h.notifications.List(ctx, params.HouseholdID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.ListNotificationsNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("list notifications: %w", err)
	}

	items := make([]oas.Notification, 0, len(list))
	for _, n := range list {
		res, err := notificationResponse(n)
		if err != nil {
			return nil, err
		}

		items = append(items, *res)
	}

	return &oas.NotificationList{Items: items}, nil
}

// MarkNotificationRead implements markNotificationRead.
func (h *NotificationHandler) MarkNotificationRead(ctx context.Context, params oas.MarkNotificationReadParams) (oas.MarkNotificationReadRes, error) {
	n, err := h.notifications.MarkRead(ctx, params.HouseholdID, params.NotificationID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrNotificationNotFound):
		return new(oas.MarkNotificationReadNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("mark notification read: %w", err)
	}

	return notificationResponse(n)
}

// ListRealmNotifications implements listRealmNotifications.
func (h *NotificationHandler) ListRealmNotifications(ctx context.Context, _ oas.ListRealmNotificationsParams,
) (oas.ListRealmNotificationsRes, error) {
	id, ok := authn.IdentityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}

	list, err := h.notifications.ListRealm(ctx, id)

	switch {
	case realmNotVisible(err):
		return new(oas.ListRealmNotificationsNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrOperatorRequired):
		return new(oas.ListRealmNotificationsForbidden(operatorRequired())), nil
	case err != nil:
		return nil, fmt.Errorf("list realm notifications: %w", err)
	}

	items := make([]oas.Notification, 0, len(list))
	for _, n := range list {
		res, err := notificationResponse(n)
		if err != nil {
			return nil, err
		}

		items = append(items, *res)
	}

	return &oas.NotificationList{Items: items}, nil
}

// MarkRealmNotificationRead implements markRealmNotificationRead.
func (h *NotificationHandler) MarkRealmNotificationRead(ctx context.Context,
	params oas.MarkRealmNotificationReadParams,
) (oas.MarkRealmNotificationReadRes, error) {
	id, ok := authn.IdentityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}

	n, err := h.notifications.MarkRealmRead(ctx, id, params.NotificationID)

	switch {
	case realmNotVisible(err), errors.Is(err, app.ErrNotificationNotFound):
		return new(oas.MarkRealmNotificationReadNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrOperatorRequired):
		return new(oas.MarkRealmNotificationReadForbidden(operatorRequired())), nil
	case err != nil:
		return nil, fmt.Errorf("mark realm notification read: %w", err)
	}

	return notificationResponse(n)
}

// notificationResponse leaves out the fields of other kinds.
func notificationResponse(n app.Notification) (*oas.Notification, error) {
	res := &oas.Notification{
		NotificationID: n.ID,
		Kind:           strings.ToUpper(string(n.Kind)),
		CreatedAt:      n.RaisedAt,
		Read:           n.Read,
	}

	optUUID := func(id uuid.UUID) oas.OptUUID {
		if id == uuid.Nil {
			return oas.OptUUID{}
		}

		return oas.NewOptUUID(id)
	}
	res.StatementImportID, res.ConnectionID, res.AccountID =
		optUUID(n.StatementImportID), optUUID(n.ConnectionID), optUUID(n.AccountID)

	if n.SuspectedDuplicates != 0 {
		res.SuspectedDuplicates = oas.NewOptInt32(int32(n.SuspectedDuplicates)) //nolint:gosec // a file's row count fits
	}

	if n.Member.ID != uuid.Nil {
		res.Member = oas.NewOptUserRef(userRefResponse(n.Member))
	}

	if n.RemovedBy.ID != uuid.Nil {
		res.RemovedBy = oas.NewOptUserRef(userRefResponse(n.RemovedBy))
	}

	if n.PromotedBy.ID != uuid.Nil {
		res.PromotedBy = oas.NewOptUserRef(userRefResponse(n.PromotedBy))
	}

	if n.DemotedBy.ID != uuid.Nil {
		res.DemotedBy = oas.NewOptUserRef(userRefResponse(n.DemotedBy))
	}

	if n.RevokedBy.ID != uuid.Nil {
		res.RevokedBy = oas.NewOptUserRef(userRefResponse(n.RevokedBy))
	}

	if m := n.Missing; m != nil {
		expected, err := amount.Of(m.ExpectedAmount, m.Currency)
		if err != nil {
			return nil, fmt.Errorf("write expected amount of notification %s: %w", n.ID, err)
		}

		res.ScheduledTransactionID = oas.NewOptUUID(m.ScheduledTransactionID)
		res.OccurrenceDate = oas.NewOptDate(m.OccurrenceDate)
		res.ExpectedAmount = oas.NewOptMoney(oas.Money{Amount: expected, Currency: oas.CurrencyCode(m.Currency)})
		res.Name = oas.NewOptString(m.Name)
	}

	return res, nil
}
