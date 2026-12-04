package app

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// MissingPaymentsSweep is the name of the worker sweep that raises the
// "missing payment" Notifications.
const MissingPaymentsSweep = "planning.missing-payments"

// EveryHousehold is the Households port time-driven work runs through: fn
// runs once per Household, each in its own transaction scoped to it, with
// no actor. One Household's failure is reported and doesn't stop the
// others.
type EveryHousehold interface {
	InEachHousehold(ctx context.Context, fn func(ctx context.Context, tx *eventstore.Tx) error) error
}

// MissingPayment is an Overdue Occurrence with no suggested Match: its
// Scheduled transaction and date, the Account, the amount expected on it in
// the Account's currency, and the Scheduled transaction's name.
type MissingPayment struct {
	ScheduledTransactionID uuid.UUID
	Date                   time.Time
	AccountID              uuid.UUID
	Expected               sharedkernel.Decimal
	Currency               string
	Name                   string
}

// Notifier is the Households port Planning raises Notifications through.
type Notifier interface {
	// RaiseMissingPayment raises the "missing payment" Notification about
	// the Occurrence, in tx. It reports false, recording nothing, when the
	// Occurrence already raised one.
	RaiseMissingPayment(ctx context.Context, tx *eventstore.Tx, missing MissingPayment) (bool, error)
}

// MissingPayments is the planning.missing-payments sweep
// (scheduled-transactions spec "Missing-payment Notifications").
type MissingPayments struct {
	households EveryHousehold
	scheduled  *ScheduledTransactions
	notifier   Notifier
}

// NewMissingPayments returns the sweep. It reads Scheduled transactions and
// their suggestions as the Scheduled transactions service does, and raises
// through Households.
func NewMissingPayments(households EveryHousehold, scheduled *ScheduledTransactions, notifier Notifier,
) *MissingPayments {
	return &MissingPayments{households: households, scheduled: scheduled, notifier: notifier}
}

// Sweep raises one "missing payment" Notification for each Overdue
// Occurrence of every Household's Scheduled transactions that has no
// suggested Match, and none for an Occurrence dated before its term was
// recorded. Each Occurrence raises one at most, so sweeping again raises
// only what became Overdue since. It returns how many it raised, and the
// errors of the Households it couldn't sweep, after sweeping the others.
func (m *MissingPayments) Sweep(ctx context.Context) (int, error) {
	// Per Household, so a transaction retried after a conflict counts once.
	perHousehold := map[uuid.UUID]int{}

	err := m.households.InEachHousehold(ctx, func(ctx context.Context, tx *eventstore.Tx) error {
		n, err := m.sweep(ctx, tx)
		perHousehold[tx.HouseholdID()] = n

		return err
	})

	raised := 0
	for _, n := range perHousehold {
		raised += n
	}

	if err != nil {
		return raised, fmt.Errorf("sweep missing payments: %w", err)
	}

	return raised, nil
}

// sweep sweeps the Household tx is set to.
func (m *MissingPayments) sweep(ctx context.Context, tx *eventstore.Tx) (int, error) {
	today := domain.DateOf(tx.Now())

	list, err := m.scheduled.reader.ScheduledTransactions(ctx, tx, nil)
	if err != nil {
		return 0, err //nolint:wrapcheck // the adapter's error
	}

	var missing []MissingPayment

	for _, st := range list {
		for _, o := range st.MissingPayments(today) {
			missing = append(missing, MissingPayment{
				ScheduledTransactionID: st.ID, Date: o.Date, AccountID: st.AccountID, Expected: o.Term.Amount,
				Currency: st.Currency, Name: st.Name,
			})
		}
	}

	if len(missing) == 0 {
		return 0, nil
	}

	suggested, err := m.scheduled.suggestionsFor(ctx, tx, list, today)
	if err != nil {
		return 0, err
	}

	raised := 0

	for _, p := range missing {
		if _, ok := suggested[domain.OccurrenceKey{ScheduledTransactionID: p.ScheduledTransactionID, Date: p.Date}]; ok {
			continue
		}

		ok, err := m.notifier.RaiseMissingPayment(ctx, tx, p)
		if err != nil {
			return 0, err //nolint:wrapcheck // the port's error
		}

		if ok {
			raised++
		}
	}

	return raised, nil
}
