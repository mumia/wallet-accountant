package app

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/ledger/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// CategoryPosting is a recorded Transaction's Posting on a Category: Amount
// is what the Category receives, so money into the Account is negative.
type CategoryPosting struct {
	CategoryID uuid.UUID
	Amount     sharedkernel.Decimal
	Currency   string
}

// TransactionRecorded is what the Ledger tells other contexts when it
// records a Transaction, reversals included. It is read from the
// Transaction's recorded event, so other contexts never decode the Ledger's
// events themselves. ReversalOf is uuid.Nil unless it is a reversal.
type TransactionRecorded struct {
	TransactionID    uuid.UUID
	ReversalOf       uuid.UUID
	TransactionDate  time.Time
	CategoryPostings []CategoryPosting
}

// TransactionRecordedIn reads ev. It reports false for any event other than
// a recorded Transaction.
func TransactionRecordedIn(ev eventstore.CloudEvent) (TransactionRecorded, bool, error) {
	if ev.Type != TransactionRecordedType {
		return TransactionRecorded{}, false, nil
	}

	var recorded domain.TransactionRecorded
	if err := json.Unmarshal(ev.Data, &recorded); err != nil {
		return TransactionRecorded{}, false, fmt.Errorf("read %s %s: %w", ev.Type, ev.ID, err)
	}

	date := recorded.TransactionDate
	if date == "" {
		date = recorded.BookingDate
	}

	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return TransactionRecorded{}, false, fmt.Errorf("read %s %s: transaction date: %w", ev.Type, ev.ID, err)
	}

	out := TransactionRecorded{TransactionID: ev.Subject, ReversalOf: recorded.ReversalOf, TransactionDate: day}

	for _, p := range recorded.Postings {
		if p.CategoryID != uuid.Nil {
			out.CategoryPostings = append(out.CategoryPostings, CategoryPosting{
				CategoryID: p.CategoryID, Amount: p.Amount, Currency: p.Currency,
			})
		}
	}

	return out, true, nil
}

// TransactionRecategorised is what the Ledger tells other contexts when a
// Transaction's Category changes from PreviousCategoryID to CategoryID.
type TransactionRecategorised struct {
	TransactionID      uuid.UUID
	CategoryID         uuid.UUID
	PreviousCategoryID uuid.UUID
}

// TransactionRecategorisedIn reads ev. It reports false for any event other
// than a Transaction's Category set.
func TransactionRecategorisedIn(ev eventstore.CloudEvent) (TransactionRecategorised, bool, error) {
	if ev.Type != TransactionCategorySetType {
		return TransactionRecategorised{}, false, nil
	}

	var set domain.TransactionCategorySet
	if err := json.Unmarshal(ev.Data, &set); err != nil {
		return TransactionRecategorised{}, false, fmt.Errorf("read %s %s: %w", ev.Type, ev.ID, err)
	}

	return TransactionRecategorised{
		TransactionID: ev.Subject, CategoryID: set.CategoryID, PreviousCategoryID: set.PreviousCategoryID,
	}, true, nil
}

// CategoryMoved is what the Ledger tells other contexts when a Category is
// placed under another parent: ParentID is uuid.Nil for the root level. At
// is when it moved.
type CategoryMoved struct {
	CategoryID uuid.UUID
	ParentID   uuid.UUID
	At         time.Time
}

// CategoryMovedIn reads ev. It reports false for any event other than a
// moved Category.
func CategoryMovedIn(ev eventstore.CloudEvent) (CategoryMoved, bool, error) {
	if ev.Type != CategoryMovedType {
		return CategoryMoved{}, false, nil
	}

	var moved domain.CategoryMoved
	if err := json.Unmarshal(ev.Data, &moved); err != nil {
		return CategoryMoved{}, false, fmt.Errorf("read %s %s: %w", ev.Type, ev.ID, err)
	}

	return CategoryMoved{CategoryID: ev.Subject, ParentID: moved.ParentID, At: ev.Time}, true, nil
}

// TransactionReversed is what the Ledger tells other contexts when it
// reverses a Transaction: TransactionID is the reversed one, ReversalID the
// Transaction that reverses it.
type TransactionReversed struct {
	TransactionID uuid.UUID
	ReversalID    uuid.UUID
}

// TransactionReversedIn reads ev. It reports false for any event other than
// a reversed Transaction.
func TransactionReversedIn(ev eventstore.CloudEvent) (TransactionReversed, bool, error) {
	if ev.Type != TransactionReversedType {
		return TransactionReversed{}, false, nil
	}

	var reversed domain.TransactionReversed
	if err := json.Unmarshal(ev.Data, &reversed); err != nil {
		return TransactionReversed{}, false, fmt.Errorf("read %s %s: %w", ev.Type, ev.ID, err)
	}

	return TransactionReversed{TransactionID: ev.Subject, ReversalID: reversed.ReversalID}, true, nil
}
