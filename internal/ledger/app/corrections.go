package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/ledger/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// TransactionDetail is a Transaction as seen from its Account: its Posting
// there and the Category on the other side.
type TransactionDetail struct {
	ID                    uuid.UUID
	AccountID             uuid.UUID
	Amount                sharedkernel.Decimal
	Currency              string
	BookingDate           time.Time
	TransactionDate       time.Time
	ValueDate             time.Time
	Description           string
	Party                 string
	CategoryID            uuid.UUID
	CategoryName          string
	ImportedTransactionID uuid.UUID
	ReversalOf            uuid.UUID
	ReversedBy            uuid.UUID
	CounterpartAccountID  uuid.UUID
	MatchID               uuid.UUID
	CreatedByTransfer     bool
	// MatchInseparable says its Match is Inseparable: Unmatching it is
	// refused. False while it has no Match.
	MatchInseparable bool
	// ScheduledMatch is the Occurrence of a Scheduled transaction it is
	// Matched to; nil while it is Matched to none.
	ScheduledMatch *ScheduledMatch
}

// chooseCategory returns the Category a User chose for the non-Account
// side, its kind, and the Household's Uncategorised Category. None, or
// Uncategorised, is Uncategorised; any other Internal Category is
// ErrInternalCategory, and a Category not in the Household
// ErrCategoryNotFound. Whether the kind fits the amount's direction is the
// caller's to check, after its own refusals (domain.FitsDirection).
func (t *Transactions) chooseCategory(ctx context.Context, tx *eventstore.Tx, chosen *uuid.UUID,
) (category, uncategorised uuid.UUID, kind domain.Kind, err error) {
	uncategorised, err = t.internal.InternalCategory(ctx, tx, domain.RoleUncategorised)
	if err != nil {
		return uuid.Nil, uuid.Nil, "", fmt.Errorf("find the uncategorised category: %w", err)
	}

	if chosen == nil || *chosen == uncategorised {
		return uncategorised, uncategorised, domain.KindInternal, nil
	}

	fold, found, err := t.categories.Folds.Load(ctx, tx, *chosen)
	if err != nil {
		return uuid.Nil, uuid.Nil, "", fmt.Errorf("load category %s: %w", *chosen, err)
	}

	switch {
	case !found:
		return uuid.Nil, uuid.Nil, "", ErrCategoryNotFound
	case fold.State.Kind == domain.KindInternal:
		return uuid.Nil, uuid.Nil, "", fmt.Errorf("%w: only Uncategorised can be chosen", ErrInternalCategory)
	}

	return *chosen, uncategorised, fold.State.Kind, nil
}

// SetCategory sets the Category of the Transaction's non-Account side, with
// Accept's rules for the Category, and moves it in or out of its Account's
// Uncategorised count for the Booking month, in one transaction. Its amount
// never changes. A reversed Transaction, a reversal and the Opening balance
// Transaction keep their Category. When an Accept recorded it, Ingestion
// marks its Imported transaction's Category source Manual, even when the
// Category didn't change (ADR-0027; consistency map: Set Transaction
// Category).
func (t *Transactions) SetCategory(ctx context.Context, household, id, category uuid.UUID) (TransactionDetail, error) {
	var out TransactionDetail

	err := t.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		state, chosen, uncategorised, err := t.setCategory(ctx, tx, id, &category)
		if err != nil {
			return err
		}

		if imported := state.ImportedTransactionID; imported != uuid.Nil {
			set := chosen
			if set == uncategorised {
				set = uuid.Nil
			}

			if err := t.ingestion.CategorySetByUser(ctx, tx, imported, id, set); err != nil {
				return err //nolint:wrapcheck // the port's error
			}
		}

		out, err = t.detail(ctx, tx, id, state)

		return err
	})
	if err != nil {
		return TransactionDetail{}, fmt.Errorf("set category of transaction %s: %w", id, err)
	}

	return out, nil
}

// Recategorise sets the Category of the Transaction's non-Account side in
// the caller's transaction, as SetCategory does but without telling
// Ingestion: Ingestion calls it to apply a Rule to an Accepted Transaction,
// or to undo that, and records the Category source itself
// (rules-and-suggestions spec "Ledger"). category is uuid.Nil for
// Uncategorised, which is refused in a closed month (ADR-0024).
func (t *Transactions) Recategorise(ctx context.Context, tx *eventstore.Tx, id, category uuid.UUID) error {
	var chosen *uuid.UUID
	if category != uuid.Nil {
		chosen = &category
	}

	if _, _, _, err := t.setCategory(ctx, tx, id, chosen); err != nil {
		return fmt.Errorf("recategorise transaction %s: %w", id, err)
	}

	return nil
}

// Uncategorised returns the Household's Uncategorised Category, in the
// caller's transaction.
func (t *Transactions) Uncategorised(ctx context.Context, tx *eventstore.Tx) (uuid.UUID, error) {
	id, err := t.internal.InternalCategory(ctx, tx, domain.RoleUncategorised)
	if err != nil {
		return uuid.Nil, fmt.Errorf("find the uncategorised category: %w", err)
	}

	return id, nil
}

// setCategory sets the Category of the Transaction's non-Account side to
// the chosen one (nil for Uncategorised) and moves it in or out of its
// Accounts' Uncategorised counts, in the caller's transaction. It returns
// the Transaction's new state, the Category set, and the Household's
// Uncategorised Category.
func (t *Transactions) setCategory(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, category *uuid.UUID,
) (state domain.TransactionState, chosen, uncategorised uuid.UUID, err error) {
	fold, found, err := t.transactions.Folds.Load(ctx, tx, id)

	switch {
	case err != nil:
		return domain.TransactionState{}, uuid.Nil, uuid.Nil, fmt.Errorf("load transaction %s: %w", id, err)
	case !found:
		return domain.TransactionState{}, uuid.Nil, uuid.Nil, ErrTransactionNotFound
	case fold.State.IsTransferLeg():
		// Before the Category is read, so any Category gets this.
		return domain.TransactionState{}, uuid.Nil, uuid.Nil, ErrTransferLeg
	}

	chosen, uncategorised, kind, err := t.chooseCategory(ctx, tx, category)
	if err != nil {
		return domain.TransactionState{}, uuid.Nil, uuid.Nil, err
	}

	res, err := t.transactions.Execute(ctx, tx, id, domain.SetTransactionCategory{CategoryID: chosen, Kind: kind})
	if err != nil {
		return domain.TransactionState{}, uuid.Nil, uuid.Nil, err //nolint:wrapcheck // the Decider's refusal or the runtime's error
	}

	for _, e := range res.Events {
		set, ok := e.Event.(domain.TransactionCategorySet)
		if !ok {
			continue
		}

		for _, p := range res.State.Postings {
			if p.AccountID == uuid.Nil {
				continue
			}

			if _, err := t.accounts.Execute(ctx, tx, p.AccountID, domain.RecategoriseTransaction{
				TransactionID:    id,
				BookingDate:      res.State.BookingDate,
				WasUncategorised: set.PreviousCategoryID == uncategorised,
				Uncategorised:    set.CategoryID == uncategorised,
			}); err != nil {
				return domain.TransactionState{}, uuid.Nil, uuid.Nil,
					fmt.Errorf("recategorise on account %s: %w", p.AccountID, err)
			}
		}
	}

	return res.State, chosen, uncategorised, nil
}

// Reverse reverses a mistaken Transaction in one transaction: it is marked
// reversed, a reversing Transaction with the opposite Postings, the same
// Booking date and a link to it is recorded, every Account it touched moves
// back (neither counts as Uncategorised any more), and through Ingestion
// its Imported transaction, if an Accept recorded it, returns to pending
// (ADR-0013, ADR-0018; consistency map: Reverse Transaction). It returns
// the reversing Transaction. The Opening balance Transaction, a reversal
// and a Transaction already reversed are refused.
//
// A Matched Transfer leg first loses its Match: the Match is removed and
// both legs are unmatched. The other leg is reversed too when it exists
// only because of this one: the cash leg an Accept as Transfer recorded on
// its own. A cash leg entered by hand stays, In transit, and so does a bank
// leg whose automatic cash leg is reversed alone. Every reversal books on
// its Account in Account ID order; a closed month of any of them refuses
// the whole command, naming that Account, and nothing is recorded
// (consistency map: Reverse Transaction (Transfer leg)).
func (t *Transactions) Reverse(ctx context.Context, household, id uuid.UUID) (TransactionDetail, error) {
	reversal, err := sharedkernel.NewID()
	if err != nil {
		return TransactionDetail{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	cascade, err := sharedkernel.NewID()
	if err != nil {
		return TransactionDetail{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	var out TransactionDetail

	err = t.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		fold, found, err := t.transactions.Folds.Load(ctx, tx, id)
		if err != nil {
			return fmt.Errorf("load transaction %s: %w", id, err)
		}

		if !found {
			return ErrTransactionNotFound
		}

		reverse := []reversing{{id: id, reversal: reversal, state: fold.State}}

		if fold.State.MatchID != uuid.Nil {
			other, err := t.unmatch(ctx, tx, id, fold.State.MatchID, domain.MatchRemovalReversed)
			if err != nil {
				return err
			}

			cascades, err := t.cascades(ctx, tx, reverse[0], other)
			if err != nil {
				return err
			}

			if cascades {
				other.reversal = cascade
				reverse = append(reverse, other)
			}
		}

		slices.SortFunc(reverse, func(a, b reversing) int {
			return strings.Compare(a.account().String(), b.account().String())
		})

		for _, r := range reverse {
			d, err := t.reverseOne(ctx, tx, r)
			if err != nil {
				return err
			}

			if r.id == id {
				out = d
			}
		}

		return nil
	})
	if err != nil {
		return TransactionDetail{}, fmt.Errorf("reverse transaction %s: %w", id, err)
	}

	return out, nil
}

// reversing is a Transaction a Reverse reverses, by reversal.
type reversing struct {
	id, reversal uuid.UUID
	state        domain.TransactionState
}

// account is the Account the Transaction is booked on, for ordering.
func (r reversing) account() uuid.UUID { return r.state.Leg(r.id).AccountID }

// cascades reports whether reversing the leg self also reverses the leg it
// was Matched to, other: the other exists only because of it. That is the
// cash leg an Accept as Transfer recorded on its own, and either leg of a
// cash ↔ cash Transfer, neither of which can stand alone. Two legs where
// either cascades from the other are inseparable.
func (t *Transactions) cascades(ctx context.Context, tx *eventstore.Tx, self, other reversing) (bool, error) {
	if other.state.CreatedByTransfer && !self.state.CreatedByTransfer {
		return true, nil
	}

	return t.bothCash(ctx, tx, self, other)
}

// inseparable reports whether reversing either of two Matched legs reverses
// the other too, so their Match can't be removed on its own: either is the
// cash leg an Accept as Transfer recorded, or both are on cash Accounts.
// It is cascades with either leg as self.
func (t *Transactions) inseparable(ctx context.Context, tx *eventstore.Tx, a, b reversing) (bool, error) {
	for _, self := range [2][2]reversing{{a, b}, {b, a}} {
		cascades, err := t.cascades(ctx, tx, self[0], self[1])
		if err != nil || cascades {
			return cascades, err
		}
	}

	return false, nil
}

// matchInseparable reports whether the Match is Inseparable, by the rule
// UnmatchTransferLegs refuses it by.
func (t *Transactions) matchInseparable(ctx context.Context, tx *eventstore.Tx, id uuid.UUID) (bool, error) {
	match, found, err := t.matches.Folds.Load(ctx, tx, id)
	if err != nil {
		return false, fmt.Errorf("load match %s: %w", id, err)
	}

	if !found {
		return false, fmt.Errorf("load match %s: %w", id, ErrMatchNotFound)
	}

	legs, err := t.matchedLegs(ctx, tx, match.State)
	if err != nil {
		return false, err
	}

	return t.inseparable(ctx, tx, legs[0], legs[1])
}

// bothCash reports whether both legs are on cash Accounts.
func (t *Transactions) bothCash(ctx context.Context, tx *eventstore.Tx, legs ...reversing) (bool, error) {
	for _, leg := range legs {
		fold, found, err := t.accounts.Folds.Load(ctx, tx, leg.account())
		if err != nil {
			return false, fmt.Errorf("load account %s: %w", leg.account(), err)
		}

		if !found || !fold.State.IsCash() {
			return false, nil
		}
	}

	return true, nil
}

// unmatch removes the Match linking the leg id to another, for reason,
// unmatches both legs, and returns the other one.
func (t *Transactions) unmatch(ctx context.Context, tx *eventstore.Tx, id, match uuid.UUID,
	reason domain.MatchRemoval,
) (reversing, error) {
	res, err := t.matches.Execute(ctx, tx, match, domain.RemoveMatch{Reason: reason})
	if err != nil {
		return reversing{}, fmt.Errorf("remove match %s: %w", match, err)
	}

	var other reversing

	for _, leg := range res.State.Legs {
		unmatched, err := t.transactions.Execute(ctx, tx, leg.TransactionID, domain.UnmatchTransaction{MatchID: match})
		if err != nil {
			return reversing{}, fmt.Errorf("unmatch transaction %s: %w", leg.TransactionID, err)
		}

		if leg.TransactionID != id {
			other = reversing{id: leg.TransactionID, state: unmatched.State}
		}
	}

	return other, nil
}

// reverseOne reverses one Transaction by r.reversal: it is marked reversed,
// each of its Accounts books the reversal (a refusal names the Account), the
// reversal is recorded, and an Accepted Imported transaction returns to
// pending through Ingestion.
func (t *Transactions) reverseOne(ctx context.Context, tx *eventstore.Tx, r reversing) (TransactionDetail, error) {
	res, err := t.transactions.Execute(ctx, tx, r.id, domain.ReverseTransaction{ReversalID: r.reversal})
	if errors.Is(err, domain.ErrTransactionNotRecorded) {
		return TransactionDetail{}, ErrTransactionNotFound
	}

	if err != nil {
		return TransactionDetail{}, err //nolint:wrapcheck // the Decider's refusal or the runtime's error
	}

	original := res.State

	uncategorised, err := t.internal.InternalCategory(ctx, tx, domain.RoleUncategorised)
	if err != nil {
		return TransactionDetail{}, fmt.Errorf("find the uncategorised category: %w", err)
	}

	record := original.Reversal(r.id)

	for _, p := range record.Postings {
		if p.AccountID == uuid.Nil {
			continue
		}

		if _, err := t.accounts.Execute(ctx, tx, p.AccountID, domain.BookReversal{
			TransactionID:    r.id,
			ReversalID:       r.reversal,
			BookingDate:      original.BookingDate,
			Amount:           p.Amount,
			WasUncategorised: original.CategoryID() == uncategorised,
		}); err != nil {
			return TransactionDetail{}, &AccountError{Account: p.AccountID, Err: fmt.Errorf("book reversal: %w", err)}
		}
	}

	recorded, err := t.transactions.Execute(ctx, tx, r.reversal, record)
	if err != nil {
		return TransactionDetail{}, fmt.Errorf("record reversal: %w", err)
	}

	if original.ImportedTransactionID != uuid.Nil {
		if err := t.ingestion.ReturnToPending(ctx, tx, original.ImportedTransactionID, r.id); err != nil {
			return TransactionDetail{}, fmt.Errorf("return imported transaction %s to pending: %w",
				original.ImportedTransactionID, err)
		}
	}

	return t.detail(ctx, tx, r.reversal, recorded.State)
}

// ReverseOpeningBalance reverses the Account's Opening balance Transaction
// in the caller's transaction, when Ingestion voids the Account's first
// Statement import: the Transaction is marked reversed, a reversal with the
// opposite Postings on the start date is recorded, linked to it, and the
// Account's balance moves back as it goes back to awaiting its first
// Statement import (ADR-0018; consistency map: Void Statement import). It
// is the only way the Opening balance Transaction is reversed.
func (t *Transactions) ReverseOpeningBalance(ctx context.Context, tx *eventstore.Tx, account, reversal uuid.UUID) error {
	fold, found, err := t.accounts.Folds.Load(ctx, tx, account)
	if err != nil {
		return fmt.Errorf("load account %s: %w", account, err)
	}

	switch {
	case !found:
		return ErrAccountNotFound
	case fold.State.AwaitingFirstStatementImport:
		return fmt.Errorf("reverse the opening balance of account %s: %w", account, domain.ErrAwaitingFirstStatementImport)
	}

	opening := fold.State.OpeningBalanceTransactionID

	res, err := t.transactions.Execute(ctx, tx, opening, domain.ReverseOpeningBalance{ReversalID: reversal})
	if err != nil {
		return fmt.Errorf("reverse opening balance transaction %s: %w", opening, err)
	}

	record := res.State.Reversal(opening)

	for _, p := range record.Postings {
		if p.AccountID != account {
			continue
		}

		if _, err := t.accounts.Execute(ctx, tx, account, domain.ReopenOpeningBalance{
			TransactionID: opening, ReversalID: reversal, Amount: p.Amount,
		}); err != nil {
			return fmt.Errorf("reopen the opening balance of account %s: %w", account, err)
		}
	}

	if _, err := t.transactions.Execute(ctx, tx, reversal, record); err != nil {
		return fmt.Errorf("record opening balance reversal: %w", err)
	}

	return nil
}

// detail is the Transaction as seen from its first Account Posting, named
// with its Category.
func (t *Transactions) detail(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, s domain.TransactionState,
) (TransactionDetail, error) {
	d := TransactionDetail{
		ID:                    id,
		BookingDate:           s.BookingDate,
		TransactionDate:       s.TransactionDate,
		ValueDate:             s.ValueDate,
		Description:           s.Description,
		Party:                 s.Party,
		CategoryID:            s.CategoryID(),
		ImportedTransactionID: s.ImportedTransactionID,
		ReversalOf:            s.ReversalOf,
		ReversedBy:            s.ReversedBy,
		CounterpartAccountID:  s.CounterpartAccountID,
		MatchID:               s.MatchID,
		CreatedByTransfer:     s.CreatedByTransfer,
	}

	for _, p := range s.Postings {
		if p.AccountID != uuid.Nil {
			d.AccountID, d.Amount, d.Currency = p.AccountID, p.Amount, p.Currency

			break
		}
	}

	if d.MatchID != uuid.Nil {
		var err error
		if d.MatchInseparable, err = t.matchInseparable(ctx, tx, d.MatchID); err != nil {
			return TransactionDetail{}, err
		}
	}

	if d.CategoryID != uuid.Nil {
		fold, found, err := t.categories.Folds.Load(ctx, tx, d.CategoryID)
		if err != nil {
			return TransactionDetail{}, fmt.Errorf("load category %s: %w", d.CategoryID, err)
		}

		if found {
			d.CategoryName = fold.State.Name
		}
	}

	matched, err := t.annotations.ScheduledMatches(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return TransactionDetail{}, err //nolint:wrapcheck // the port's error
	}

	if m, ok := matched[id]; ok {
		d.ScheduledMatch = &m
	}

	return d, nil
}
