package domain

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider"
)

// RuleDefinition is what a Rule applies: its conditions and its Category,
// with the Category's kind for Fits. It is a Rule's proposed definition
// while it is previewed or changed.
type RuleDefinition struct {
	Conditions   RuleConditions
	CategoryID   sharedkernel.ID
	CategoryKind CategoryKind
}

// RowOf is an Imported transaction with its ID.
type RowOf struct {
	ID    sharedkernel.ID
	State ImportedTransactionState
}

// Recategorisation is a row a retroactive apply recategorises, and the
// other enabled Rules that match it and whose Category fits it, by ID.
type Recategorisation struct {
	Row                RowOf
	OverlappingRuleIDs []sharedkernel.ID
}

// Recategorisations is every row of rows a Rule with the definition
// recategorises when it is applied retroactively (rules-and-suggestions
// spec "Retroactive apply"): Accepted, not a Transfer leg, its Category
// source not Manual, matched by the definition with a Category that fits
// its direction, and in a Category other than the definition's, closed
// months included. They come latest Booking date first, then by ID,
// latest first. Overlapping Rules are rules other than self that match the
// row and whose Category fits it; self is the Rule being applied, or the
// zero ID.
func Recategorisations(d RuleDefinition, self sharedkernel.ID, rows []RowOf, rules []SuggestingRule,
) []Recategorisation {
	out := []Recategorisation{}

	for _, r := range rows {
		s := r.State

		if s.State != ImportedAccepted || s.TransferLeg || s.Source.Kind == SourceManual ||
			!d.Conditions.Matches(s) || !Fits(d.CategoryKind, s.Amount) || s.CategoryID == d.CategoryID {
			continue
		}

		overlapping := []sharedkernel.ID{}

		for _, rule := range rules {
			if rule.ID != self && rule.Conditions.Matches(s) && Fits(rule.CategoryKind, s.Amount) {
				overlapping = append(overlapping, rule.ID)
			}
		}

		slices.SortFunc(overlapping, func(a, b sharedkernel.ID) int { return cmp.Compare(a.String(), b.String()) })

		out = append(out, Recategorisation{Row: r, OverlappingRuleIDs: overlapping})
	}

	slices.SortFunc(out, func(a, b Recategorisation) int {
		if c := b.Row.State.BookingDate.Compare(a.Row.State.BookingDate); c != 0 {
			return c
		}

		return cmp.Compare(b.Row.ID.String(), a.Row.ID.String())
	})

	return out
}

// RuleApplicationOutcome is what became of one row of a Rule application.
type RuleApplicationOutcome string

// The outcomes: APPLIED until the Rule application is undone, then one of
// the others.
const (
	OutcomeApplied            RuleApplicationOutcome = "APPLIED"
	OutcomeRestored           RuleApplicationOutcome = "RESTORED"
	OutcomeSkippedChanged     RuleApplicationOutcome = "SKIPPED_CHANGED"
	OutcomeSkippedReversed    RuleApplicationOutcome = "SKIPPED_REVERSED"
	OutcomeSkippedClosedMonth RuleApplicationOutcome = "SKIPPED_CLOSED_MONTH"
)

// UndoOutcome is what undoing a Rule application of the Rule does to one of
// its rows, now in the state row (rules-and-suggestions spec "Undo"):
//   - SKIPPED_REVERSED when it is no longer Accepted by the Transaction the
//     apply recategorised;
//   - SKIPPED_CHANGED when its Category isn't the applied one any more, or
//     its source isn't a Rule source naming the Rule;
//   - SKIPPED_CLOSED_MONTH when its previous Category is Uncategorised and
//     its Booking month is before openMonth, its Account's Open month
//     (YYYY-MM), as nothing goes into Uncategorised in a closed month
//     (ADR-0024);
//   - RESTORED otherwise.
func UndoOutcome(item RuleApplicationItem, rule sharedkernel.ID, row ImportedTransactionState, openMonth string,
) RuleApplicationOutcome {
	switch {
	case row.State != ImportedAccepted || row.TransactionID != item.TransactionID:
		return OutcomeSkippedReversed
	case row.CategoryID != item.AppliedCategoryID || row.Source.Kind != SourceRule ||
		!slices.Contains(row.Source.RuleIDs, rule):
		return OutcomeSkippedChanged
	case item.PreviousCategoryID == sharedkernel.NilID && row.BookingDate.Format(MonthLayout) < openMonth:
		return OutcomeSkippedClosedMonth
	default:
		return OutcomeRestored
	}
}

var (
	// ErrRuleApplicationAlreadyRecorded is returned for recording a Rule
	// application twice.
	ErrRuleApplicationAlreadyRecorded = errors.New("rule application already recorded")
	// ErrRuleApplicationNotRecorded is returned for undoing a Rule
	// application that doesn't exist.
	ErrRuleApplicationNotRecorded = errors.New("rule application not recorded")
	// ErrRuleApplicationEmpty is returned for recording a Rule application
	// that recategorises nothing: none is recorded then.
	ErrRuleApplicationEmpty = errors.New("a rule application recategorises at least one transaction")
	// ErrRuleApplicationRuleRequired is returned for recording a Rule
	// application without its Rule.
	ErrRuleApplicationRuleRequired = errors.New("rule application rule required")
	// ErrRuleApplicationUndone is returned for undoing a Rule application
	// again: it is undone once.
	ErrRuleApplicationUndone = errors.New("rule application already undone")
	// ErrUndoOutcomes is returned for an undo that doesn't give exactly one
	// undo outcome for each row.
	ErrUndoOutcomes = errors.New("an undo gives one outcome for each row of the rule application")
)

// RuleApplicationItem is one row a Rule application recategorised: the
// Imported transaction, the Ledger Transaction that booked it, its Category
// and source before (the zero ID and no source for Uncategorised), and the
// Category it was given.
type RuleApplicationItem struct {
	ImportedTransactionID sharedkernel.ID   `json:"importedtransactionid"`
	TransactionID         sharedkernel.ID   `json:"transactionid"`
	PreviousCategoryID    sharedkernel.ID   `json:"previouscategoryid,omitzero"`
	PreviousSource        SourceKind        `json:"previoussource,omitempty"`
	PreviousRuleIDs       []sharedkernel.ID `json:"previousruleids,omitempty"`
	AppliedCategoryID     sharedkernel.ID   `json:"appliedcategoryid"`
}

// PreviousCategorySource is the item's Category source before the apply.
func (i RuleApplicationItem) PreviousCategorySource() CategorySource {
	return CategorySource{Kind: i.PreviousSource, RuleIDs: i.PreviousRuleIDs}
}

// ItemOutcome is what became of one row of a Rule application.
type ItemOutcome struct {
	ImportedTransactionID sharedkernel.ID        `json:"importedtransactionid"`
	Outcome               RuleApplicationOutcome `json:"outcome"`
}

// RuleApplicationState is a Rule application's fold. Items keep the order
// they were recorded in, with their Outcomes alongside.
type RuleApplicationState struct {
	Recorded  bool
	RuleID    sharedkernel.ID
	AppliedAt time.Time
	AppliedBy sharedkernel.ID
	Items     []RuleApplicationItem
	Outcomes  []RuleApplicationOutcome
	Undone    bool
	UndoneAt  time.Time
	UndoneBy  sharedkernel.ID
}

// Restored counts the rows its undo restored.
func (s RuleApplicationState) Restored() int {
	return countOutcomes(s.Outcomes, func(o RuleApplicationOutcome) bool { return o == OutcomeRestored })
}

// Skipped counts the rows its undo skipped.
func (s RuleApplicationState) Skipped() int {
	return countOutcomes(s.Outcomes, func(o RuleApplicationOutcome) bool {
		return o != OutcomeRestored && o != OutcomeApplied
	})
}

func countOutcomes(outcomes []RuleApplicationOutcome, f func(RuleApplicationOutcome) bool) int {
	n := 0

	for _, o := range outcomes {
		if f(o) {
			n++
		}
	}

	return n
}

type (
	// RuleApplicationCommand is a command to a Rule application.
	RuleApplicationCommand interface{ isRuleApplicationCommand() }

	// RecordRuleApplication records that the Rule recategorised Items, in
	// the same database transaction (ADR-0013).
	RecordRuleApplication struct {
		RuleID sharedkernel.ID
		Items  []RuleApplicationItem
	}

	// UndoRuleApplication records the undo of a Rule application, with what
	// became of each of its rows (UndoOutcome), in the same database
	// transaction as the restores.
	UndoRuleApplication struct {
		Outcomes []ItemOutcome
	}
)

func (RecordRuleApplication) isRuleApplicationCommand() {}
func (UndoRuleApplication) isRuleApplicationCommand()   {}

type (
	// RuleApplicationEvent is a Rule application's event.
	RuleApplicationEvent interface{ isRuleApplicationEvent() }

	// RuleApplied is recorded when a Rule recategorises Accepted
	// Transactions: when and by whom are the event's own.
	RuleApplied struct {
		RuleID sharedkernel.ID       `json:"ruleid"`
		Items  []RuleApplicationItem `json:"items"`
	}

	// RuleApplicationUndone is recorded when a Rule application is undone,
	// with what became of each row.
	RuleApplicationUndone struct {
		Outcomes []ItemOutcome `json:"outcomes"`
	}
)

func (RuleApplied) isRuleApplicationEvent()           {}
func (RuleApplicationUndone) isRuleApplicationEvent() {}

// RuleApplication is the Rule application Decider.
var RuleApplication = decider.Decider[RuleApplicationState, RuleApplicationCommand, RuleApplicationEvent]{
	Decide: decideRuleApplication,
	Evolve: evolveRuleApplication,
}

func decideRuleApplication(s RuleApplicationState, c RuleApplicationCommand) ([]RuleApplicationEvent, error) {
	switch c := c.(type) {
	case RecordRuleApplication:
		switch {
		case s.Recorded:
			return nil, ErrRuleApplicationAlreadyRecorded
		case c.RuleID == sharedkernel.NilID:
			return nil, ErrRuleApplicationRuleRequired
		case len(c.Items) == 0:
			return nil, ErrRuleApplicationEmpty
		}

		return []RuleApplicationEvent{RuleApplied(c)}, nil
	case UndoRuleApplication:
		switch {
		case !s.Recorded:
			return nil, ErrRuleApplicationNotRecorded
		case s.Undone:
			return nil, ErrRuleApplicationUndone
		}

		if err := undoOutcomes(s.Items, c.Outcomes); err != nil {
			return nil, err
		}

		return []RuleApplicationEvent{RuleApplicationUndone(c)}, nil
	default:
		return nil, nil
	}
}

// undoOutcomes checks an undo gives each item, in order, an outcome other
// than APPLIED.
func undoOutcomes(items []RuleApplicationItem, outcomes []ItemOutcome) error {
	if len(outcomes) != len(items) {
		return ErrUndoOutcomes
	}

	for n, o := range outcomes {
		switch {
		case o.ImportedTransactionID != items[n].ImportedTransactionID:
			return ErrUndoOutcomes
		case o.Outcome == OutcomeRestored, o.Outcome == OutcomeSkippedChanged, o.Outcome == OutcomeSkippedReversed,
			o.Outcome == OutcomeSkippedClosedMonth:
		default:
			return ErrUndoOutcomes
		}
	}

	return nil
}

func evolveRuleApplication(s RuleApplicationState, e decider.Envelope[RuleApplicationEvent]) RuleApplicationState {
	switch ev := e.Event.(type) {
	case RuleApplied:
		s.Recorded, s.RuleID, s.AppliedAt, s.AppliedBy, s.Items = true, ev.RuleID, e.Time, e.ActorID, ev.Items
		s.Outcomes = make([]RuleApplicationOutcome, len(ev.Items))

		for n := range s.Outcomes {
			s.Outcomes[n] = OutcomeApplied
		}
	case RuleApplicationUndone:
		s.Undone, s.UndoneAt, s.UndoneBy = true, e.Time, e.ActorID

		s.Outcomes = make([]RuleApplicationOutcome, len(ev.Outcomes))
		for n, o := range ev.Outcomes {
			s.Outcomes[n] = o.Outcome
		}
	}

	return s
}
