package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider"
)

// ScheduledRefusal is why a Scheduled transaction command is refused: the
// contract's names.
type ScheduledRefusal string

// The reasons a Scheduled transaction command is refused.
const (
	// ScheduledBlankName: the name is blank once trimmed.
	ScheduledBlankName ScheduledRefusal = "BLANK_NAME"
	// ScheduledZeroAmount: an expected amount of zero.
	ScheduledZeroAmount ScheduledRefusal = "ZERO_AMOUNT"
	// ScheduledInvalidAmount: an amount in another currency than the
	// Account's, or with more than its decimal places.
	ScheduledInvalidAmount ScheduledRefusal = "INVALID_AMOUNT"
	// ScheduledInvalidTolerance: a tolerance below zero, in another
	// currency than the Account's, or with more than its decimal places.
	ScheduledInvalidTolerance ScheduledRefusal = "INVALID_TOLERANCE"
	// ScheduledNoCategoryOrTransfer: neither a Category nor a Counterpart
	// Account.
	ScheduledNoCategoryOrTransfer ScheduledRefusal = "NO_CATEGORY_OR_TRANSFER"
	// ScheduledCategoryAndTransfer: both a Category and a Counterpart
	// Account.
	ScheduledCategoryAndTransfer ScheduledRefusal = "CATEGORY_AND_TRANSFER"
	// ScheduledDirectionMismatch: an Income Category with money out, or an
	// Expense Category with money in (ADR-0004).
	ScheduledDirectionMismatch ScheduledRefusal = "DIRECTION_MISMATCH"
	// ScheduledInvalidRecurrence: an unknown kind, an interval or a day out
	// of range, or a change from before the start date.
	ScheduledInvalidRecurrence ScheduledRefusal = "INVALID_RECURRENCE"
	// ScheduledEndBeforeStart: an end date before the start date.
	ScheduledEndBeforeStart ScheduledRefusal = "END_BEFORE_START"
	// ScheduledEndAndCount: both an end date and a number of Occurrences.
	ScheduledEndAndCount ScheduledRefusal = "END_AND_COUNT"
	// ScheduledSettledOccurrence: a change, or an end date, on or before
	// the date of the latest Matched or Skipped Occurrence.
	ScheduledSettledOccurrence ScheduledRefusal = "SETTLED_OCCURRENCE"
	// ScheduledUnknownAccount: a Counterpart Account that isn't the
	// Household's.
	ScheduledUnknownAccount ScheduledRefusal = "UNKNOWN_ACCOUNT"
	// ScheduledSameAccount: the Counterpart Account is the Account itself.
	ScheduledSameAccount ScheduledRefusal = "SAME_ACCOUNT"
	// ScheduledCurrencyMismatch: the two Accounts' currencies differ.
	ScheduledCurrencyMismatch ScheduledRefusal = "CURRENCY_MISMATCH"
	// ScheduledAccountKindNotSupported: a loan or crypto wallet Account in a
	// Scheduled Transfer.
	ScheduledAccountKindNotSupported ScheduledRefusal = "ACCOUNT_KIND_NOT_SUPPORTED"
)

// MaxOccurrences is the most Occurrences an end after a number of them can
// count.
const MaxOccurrences = 999

var (
	// ErrInvalidScheduledTransaction is returned, as an
	// *InvalidScheduledTransactionError, for a command that is refused.
	ErrInvalidScheduledTransaction = errors.New("invalid scheduled transaction")
	// ErrScheduledTransactionNotFound is returned for a command to a
	// Scheduled transaction that was never created, or was deleted.
	ErrScheduledTransactionNotFound = errors.New("scheduled transaction not found")
	// ErrScheduledTransactionExists is returned for creating one again.
	ErrScheduledTransactionExists = errors.New("scheduled transaction already exists")
	// ErrScheduledTransactionSettled is returned for deleting a Scheduled
	// transaction one of whose Occurrences was ever Matched or Skipped.
	ErrScheduledTransactionSettled = errors.New("scheduled transaction has settled occurrences")
	// ErrInvalidMatchingWindow is returned for a matching window out of
	// 0–31 days.
	ErrInvalidMatchingWindow = errors.New("matching window out of range")
	// ErrInvalidOccurrences is returned for a number of Occurrences out of
	// 1–999.
	ErrInvalidOccurrences = errors.New("occurrences out of range")
	// ErrDateRequired is returned for a term without its from date.
	ErrDateRequired = errors.New("scheduled transaction date required")
)

// InvalidScheduledTransactionError is a Scheduled transaction command
// refused, and why.
type InvalidScheduledTransactionError struct {
	Reason ScheduledRefusal
}

func (e *InvalidScheduledTransactionError) Error() string {
	return fmt.Sprintf("%s: %s", ErrInvalidScheduledTransaction, e.Reason)
}

func (e *InvalidScheduledTransactionError) Unwrap() error { return ErrInvalidScheduledTransaction }

func refusedScheduled(reason ScheduledRefusal) error {
	return &InvalidScheduledTransactionError{Reason: reason}
}

// SettlementKind is what happened to a settled Occurrence.
type SettlementKind string

// The settlement kinds.
const (
	SettlementMatched SettlementKind = "MATCHED"
	SettlementSkipped SettlementKind = "SKIPPED"
)

// Settlement is what is stored for one Occurrence: Matched to a
// Transaction, or Skipped.
type Settlement struct {
	Date          time.Time        `json:"date"`
	Kind          SettlementKind   `json:"kind"`
	TransactionID *sharedkernel.ID `json:"transactionid,omitempty"`
}

// ScheduledTransactionState is a Scheduled transaction's fold. Currency is
// the Account's currency code, which its amounts are in. EverSettled stays
// true once any Occurrence was Matched or Skipped, even if that was undone.
type ScheduledTransactionState struct {
	Created            bool
	Name               string
	AccountID          sharedkernel.ID
	Currency           string
	Schedule           Schedule
	MatchingWindowDays int
	Settlements        []Settlement
	EverSettled        bool
	Deleted            bool
}

// Live reports whether the Scheduled transaction exists and isn't deleted.
func (s ScheduledTransactionState) Live() bool { return s.Created && !s.Deleted }

// LatestSettled returns the date of the latest Matched or Skipped
// Occurrence; false when none is.
func (s ScheduledTransactionState) LatestSettled() (time.Time, bool) {
	var (
		latest time.Time
		found  bool
	)

	for _, st := range s.Settlements {
		if !found || st.Date.After(latest) {
			latest, found = st.Date, true
		}
	}

	return latest, found
}

// Settlement returns what is stored for the Occurrence dated date; false
// when it is unsettled.
func (s ScheduledTransactionState) Settlement(date time.Time) (Settlement, bool) {
	for _, st := range s.Settlements {
		if st.Date.Equal(date) {
			return st, true
		}
	}

	return Settlement{}, false
}

// StateOf returns the state of the Occurrence dated date, today being the
// UTC date: MATCHED or SKIPPED when that is stored for it, its DateState
// otherwise.
func (s ScheduledTransactionState) StateOf(date, today time.Time) OccurrenceState {
	if st, ok := s.Settlement(date); ok {
		if st.Kind == SettlementSkipped {
			return StateSkipped
		}

		return StateMatched
	}

	return DateState(date, today, s.MatchingWindowDays)
}

// AccountFacts is what the Decider needs of an Account, read by the
// application service. CanTransfer is false for the kinds that can't be in
// a Transfer yet: loans and crypto wallets.
type AccountFacts struct {
	ID          sharedkernel.ID
	Currency    sharedkernel.Currency
	CanTransfer bool
}

// CategoryFacts is what the Decider needs of the Category, read by the
// application service: an Income or Expense Category of the Household.
type CategoryFacts struct {
	ID     sharedkernel.ID
	Income bool
}

// TermRequest is a term as a command gives it: a Category, or a
// Counterpart Account for a Scheduled Transfer. A nil Tolerance is exact.
type TermRequest struct {
	From        time.Time
	Amount      Money
	Tolerance   *Money
	Category    *CategoryFacts
	Counterpart *AccountFacts
	Party       string
	Recurrence  Recurrence
}

type (
	// ScheduledTransactionCommand is a command to a Scheduled transaction.
	ScheduledTransactionCommand interface{ isScheduledTransactionCommand() }

	// CreateScheduledTransaction creates the Scheduled transaction on the
	// Account with its first term from the start date (Term.From). At most
	// one of End and Occurrences ends it; Occurrences is turned into an end
	// date. A nil MatchingWindowDays is the default.
	CreateScheduledTransaction struct {
		Name               string
		Account            AccountFacts
		Term               TermRequest
		End                *time.Time
		Occurrences        *int
		MatchingWindowDays *int
	}

	// ChangeScheduledTransaction gives the Scheduled transaction a whole new
	// term from its From date, replacing every later term. Account is the
	// Scheduled transaction's own.
	ChangeScheduledTransaction struct {
		Account AccountFacts
		Term    TermRequest
	}

	// UpdateScheduledTransaction changes what isn't dated: the name, the
	// matching window, or the end date, each when given. SetEnd says End is
	// given; a nil End then removes the end.
	UpdateScheduledTransaction struct {
		Name               *string
		MatchingWindowDays *int
		SetEnd             bool
		End                *time.Time
	}

	// DeleteScheduledTransaction deletes the Scheduled transaction.
	DeleteScheduledTransaction struct{}
)

func (CreateScheduledTransaction) isScheduledTransactionCommand() {}
func (ChangeScheduledTransaction) isScheduledTransactionCommand() {}
func (UpdateScheduledTransaction) isScheduledTransactionCommand() {}
func (DeleteScheduledTransaction) isScheduledTransactionCommand() {}

type (
	// ScheduledTransactionEvent is a Scheduled transaction's event.
	ScheduledTransactionEvent interface{ isScheduledTransactionEvent() }

	// ScheduledTransactionCreated is recorded when a Scheduled transaction
	// is created: its name, Account (and that Account's currency), first
	// term, matching window and end date.
	ScheduledTransactionCreated struct {
		Name               string          `json:"name"`
		AccountID          sharedkernel.ID `json:"accountid"`
		Currency           string          `json:"currency"`
		Term               Term            `json:"term"`
		MatchingWindowDays int             `json:"matchingwindowdays"`
		End                *time.Time      `json:"end,omitempty"`
	}

	// ScheduledTransactionChanged is recorded when a term from a date
	// replaces every term from that date on.
	ScheduledTransactionChanged struct {
		Term Term `json:"term"`
	}

	// ScheduledTransactionUpdated is recorded when the name, the matching
	// window or the end date changes: it holds all three as they are now.
	ScheduledTransactionUpdated struct {
		Name               string     `json:"name"`
		MatchingWindowDays int        `json:"matchingwindowdays"`
		End                *time.Time `json:"end,omitempty"`
	}

	// ScheduledTransactionDeleted is recorded when a Scheduled transaction
	// is deleted.
	ScheduledTransactionDeleted struct{}
)

func (ScheduledTransactionCreated) isScheduledTransactionEvent() {}
func (ScheduledTransactionChanged) isScheduledTransactionEvent() {}
func (ScheduledTransactionUpdated) isScheduledTransactionEvent() {}
func (ScheduledTransactionDeleted) isScheduledTransactionEvent() {}

// ScheduledTransaction is the Scheduled transaction Decider: one stream per
// Scheduled transaction, its ID a UUIDv7.
var ScheduledTransaction = decider.Decider[ScheduledTransactionState, ScheduledTransactionCommand,
	ScheduledTransactionEvent]{
	Decide: decideScheduled,
	Evolve: evolveScheduled,
}

func decideScheduled(s ScheduledTransactionState, c ScheduledTransactionCommand) ([]ScheduledTransactionEvent, error) {
	if _, ok := c.(CreateScheduledTransaction); !ok && !s.Live() {
		return nil, ErrScheduledTransactionNotFound
	}

	switch c := c.(type) {
	case CreateScheduledTransaction:
		return createScheduled(s, c)
	case ChangeScheduledTransaction:
		return changeScheduled(s, c)
	case UpdateScheduledTransaction:
		return updateScheduled(s, c)
	case DeleteScheduledTransaction:
		if s.EverSettled {
			return nil, ErrScheduledTransactionSettled
		}

		return []ScheduledTransactionEvent{ScheduledTransactionDeleted{}}, nil
	case MatchOccurrence:
		return matchOccurrence(s, c)
	case UnmatchOccurrence:
		return unmatchOccurrence(s, c)
	case SkipOccurrence:
		return skipOccurrence(s, c)
	case UnskipOccurrence:
		return unskipOccurrence(s, c)
	default:
		return nil, nil
	}
}

// createScheduled checks the Scheduled transaction (scheduled-transactions
// spec "Validation") and records it.
func createScheduled(s ScheduledTransactionState, c CreateScheduledTransaction,
) ([]ScheduledTransactionEvent, error) {
	if s.Created {
		return nil, ErrScheduledTransactionExists
	}

	name := strings.TrimSpace(c.Name)
	if name == "" {
		return nil, refusedScheduled(ScheduledBlankName)
	}

	term, err := checkTerm(c.Term, c.Account)
	if err != nil {
		return nil, err
	}

	window, err := matchingWindow(c.MatchingWindowDays, DefaultMatchingWindowDays)
	if err != nil {
		return nil, err
	}

	end := c.End
	schedule := Schedule{Terms: []Term{term}}

	switch {
	case c.End != nil && c.Occurrences != nil:
		return nil, refusedScheduled(ScheduledEndAndCount)
	case c.End != nil:
		if err := checkEnd(s, schedule, *c.End); err != nil {
			return nil, err
		}

		end = new(DateOf(*c.End))
	case c.Occurrences != nil:
		if *c.Occurrences < 1 || *c.Occurrences > MaxOccurrences {
			return nil, ErrInvalidOccurrences
		}

		end = new(schedule.EndAfter(*c.Occurrences))
	}

	return []ScheduledTransactionEvent{ScheduledTransactionCreated{
		Name: name, AccountID: c.Account.ID, Currency: c.Account.Currency.Code(), Term: term,
		MatchingWindowDays: window, End: end,
	}}, nil
}

// changeScheduled checks the new term and records it, unless it changes
// nothing. It can't start before the start date, nor on or before the
// latest settled Occurrence.
func changeScheduled(s ScheduledTransactionState, c ChangeScheduledTransaction,
) ([]ScheduledTransactionEvent, error) {
	term, err := checkTerm(c.Term, c.Account)
	if err != nil {
		return nil, err
	}

	if term.From.Before(s.Schedule.Start()) {
		return nil, refusedScheduled(ScheduledInvalidRecurrence)
	}

	if latest, ok := s.LatestSettled(); ok && !term.From.After(latest) {
		return nil, refusedScheduled(ScheduledSettledOccurrence)
	}

	if _, changed := s.Schedule.With(term); !changed {
		return nil, nil
	}

	return []ScheduledTransactionEvent{ScheduledTransactionChanged{Term: term}}, nil
}

// updateScheduled checks what is given and records the Scheduled
// transaction's name, window and end as they are now, unless none changes.
func updateScheduled(s ScheduledTransactionState, c UpdateScheduledTransaction,
) ([]ScheduledTransactionEvent, error) {
	out := ScheduledTransactionUpdated{Name: s.Name, MatchingWindowDays: s.MatchingWindowDays, End: s.Schedule.End}

	if c.Name != nil {
		if out.Name = strings.TrimSpace(*c.Name); out.Name == "" {
			return nil, refusedScheduled(ScheduledBlankName)
		}
	}

	window, err := matchingWindow(c.MatchingWindowDays, s.MatchingWindowDays)
	if err != nil {
		return nil, err
	}

	out.MatchingWindowDays = window

	if c.SetEnd {
		out.End = nil

		if c.End != nil {
			if err := checkEnd(s, s.Schedule, *c.End); err != nil {
				return nil, err
			}

			out.End = new(DateOf(*c.End))
		}
	}

	if out.Name == s.Name && out.MatchingWindowDays == s.MatchingWindowDays && sameDate(out.End, s.Schedule.End) {
		return nil, nil
	}

	return []ScheduledTransactionEvent{out}, nil
}

func sameDate(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}

	return a.Equal(*b)
}

// checkEnd checks an end date: not before the start date, and after the
// latest settled Occurrence.
func checkEnd(s ScheduledTransactionState, schedule Schedule, end time.Time) error {
	end = DateOf(end)

	if end.Before(schedule.Start()) {
		return refusedScheduled(ScheduledEndBeforeStart)
	}

	if latest, ok := s.LatestSettled(); ok && !end.After(latest) {
		return refusedScheduled(ScheduledSettledOccurrence)
	}

	return nil
}

// matchingWindow returns the window given, or the fallback; one out of
// 0–31 days is refused.
func matchingWindow(given *int, fallback int) (int, error) {
	if given == nil {
		return fallback, nil
	}

	if *given < 0 || *given > MaxMatchingWindowDays {
		return 0, ErrInvalidMatchingWindow
	}

	return *given, nil
}

// checkTerm checks a term on the Account and returns it as recorded: its
// dates at midnight UTC, its tolerance 0 when none is given, its Party
// trimmed and its recurrence normalised from its anchor.
func checkTerm(r TermRequest, account AccountFacts) (Term, error) {
	if r.From.IsZero() {
		return Term{}, ErrDateRequired
	}

	switch {
	case r.Category == nil && r.Counterpart == nil:
		return Term{}, refusedScheduled(ScheduledNoCategoryOrTransfer)
	case r.Category != nil && r.Counterpart != nil:
		return Term{}, refusedScheduled(ScheduledCategoryAndTransfer)
	case r.Amount.Amount.IsZero():
		return Term{}, refusedScheduled(ScheduledZeroAmount)
	case !inCurrency(r.Amount, account.Currency):
		return Term{}, refusedScheduled(ScheduledInvalidAmount)
	}

	term := Term{From: DateOf(r.From), Amount: r.Amount.Amount, Party: strings.TrimSpace(r.Party)}

	if r.Tolerance != nil {
		if r.Tolerance.Amount.IsNegative() || !inCurrency(*r.Tolerance, account.Currency) {
			return Term{}, refusedScheduled(ScheduledInvalidTolerance)
		}

		term.Tolerance = r.Tolerance.Amount
	}

	if r.Counterpart != nil {
		if err := checkCounterpart(account, *r.Counterpart); err != nil {
			return Term{}, err
		}

		term.CounterpartAccountID = new(r.Counterpart.ID)
	} else {
		// ADR-0004. A Scheduled Transfer has no direction check: the
		// amount's sign is the Account's side, as for a Transfer leg.
		if r.Category.Income != r.Amount.Amount.IsPositive() {
			return Term{}, refusedScheduled(ScheduledDirectionMismatch)
		}

		term.CategoryID = new(r.Category.ID)
	}

	recurrence, ok := r.Recurrence.Normalised(term.From)
	if !ok {
		return Term{}, refusedScheduled(ScheduledInvalidRecurrence)
	}

	term.Recurrence = recurrence

	return term, nil
}

// checkCounterpart checks a Scheduled Transfer's Counterpart Account as a
// Transfer's is checked: not the Account itself, in the same currency, and
// neither a loan nor a crypto wallet on either side.
func checkCounterpart(account, counterpart AccountFacts) error {
	switch {
	case counterpart.ID == account.ID:
		return refusedScheduled(ScheduledSameAccount)
	case counterpart.Currency.Code() != account.Currency.Code():
		return refusedScheduled(ScheduledCurrencyMismatch)
	case !account.CanTransfer || !counterpart.CanTransfer:
		return refusedScheduled(ScheduledAccountKindNotSupported)
	default:
		return nil
	}
}

// inCurrency reports whether the money is in the currency, with no more
// than its decimal places.
func inCurrency(m Money, c sharedkernel.Currency) bool {
	return m.Currency == c.Code() && m.Amount.Equal(m.Amount.Round(int32(c.Decimals()))) //nolint:gosec // at most 18 places
}

func evolveScheduled(s ScheduledTransactionState, e decider.Envelope[ScheduledTransactionEvent],
) ScheduledTransactionState {
	recorded := DateOf(e.Time)

	switch ev := e.Event.(type) {
	case ScheduledTransactionCreated:
		term := ev.Term
		term.RecordedOn = recorded
		s = ScheduledTransactionState{
			Created: true, Name: ev.Name, AccountID: ev.AccountID, Currency: ev.Currency,
			Schedule: Schedule{Terms: []Term{term}, End: ev.End}, MatchingWindowDays: ev.MatchingWindowDays,
		}
	case ScheduledTransactionChanged:
		term := ev.Term
		term.RecordedOn = recorded
		s.Schedule, _ = s.Schedule.With(term)
	case ScheduledTransactionUpdated:
		s.Name, s.MatchingWindowDays, s.Schedule.End = ev.Name, ev.MatchingWindowDays, ev.End
	case ScheduledTransactionDeleted:
		s.Deleted = true
	case OccurrenceMatched:
		s = s.settle(Settlement{Date: DateOf(ev.Date), Kind: SettlementMatched, TransactionID: new(ev.TransactionID)})
	case OccurrenceSkipped:
		s = s.settle(Settlement{Date: DateOf(ev.Date), Kind: SettlementSkipped})
	case OccurrenceUnmatched:
		s = s.unsettle(DateOf(ev.Date))
	case OccurrenceUnskipped:
		s = s.unsettle(DateOf(ev.Date))
	}

	return s
}
