package domain

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// MatchRefusal is why Matching, Unmatching, Skipping or Unskipping an
// Occurrence is refused: the contract's names.
type MatchRefusal string

// The reasons an Occurrence command is refused.
const (
	// MatchNotACandidate: the Transaction isn't a candidate for the
	// Occurrence (scheduled-transactions spec "Matching").
	MatchNotACandidate MatchRefusal = "NOT_A_CANDIDATE"
	// MatchTransactionAlreadyMatched: the Transaction is Matched to another
	// Occurrence.
	MatchTransactionAlreadyMatched MatchRefusal = "TRANSACTION_ALREADY_MATCHED"
	// MatchOccurrenceSettled: the Occurrence is already Matched (to another
	// Transaction) or Skipped.
	MatchOccurrenceSettled MatchRefusal = "OCCURRENCE_SETTLED"
	// MatchNoSuchOccurrence: the Scheduled transaction produces no
	// Occurrence on the date.
	MatchNoSuchOccurrence MatchRefusal = "NO_SUCH_OCCURRENCE"
)

// ErrInvalidOccurrenceMatch is returned, as an *InvalidOccurrenceMatchError,
// for an Occurrence command that is refused.
var ErrInvalidOccurrenceMatch = errors.New("invalid occurrence match")

// InvalidOccurrenceMatchError is an Occurrence command refused, and why.
type InvalidOccurrenceMatchError struct {
	Reason MatchRefusal
}

func (e *InvalidOccurrenceMatchError) Error() string {
	return fmt.Sprintf("%s: %s", ErrInvalidOccurrenceMatch, e.Reason)
}

func (e *InvalidOccurrenceMatchError) Unwrap() error { return ErrInvalidOccurrenceMatch }

func refusedMatch(reason MatchRefusal) error {
	return &InvalidOccurrenceMatchError{Reason: reason}
}

// UnmatchReason is why an Occurrence was Unmatched.
type UnmatchReason string

// The Unmatch reasons.
const (
	// UnmatchedByUser: a member Unmatched it.
	UnmatchedByUser UnmatchReason = "USER"
	// UnmatchedByReversal: its Transaction was reversed.
	UnmatchedByReversal UnmatchReason = "REVERSED"
)

// Candidate is a booked Transaction's Posting on an Account, as Matching
// needs it: Date is its Transaction date, CategoryID the Category on its
// other side (the zero ID when none), and CounterpartAccountID the other
// Account of a Transfer leg (the zero ID otherwise).
type Candidate struct {
	TransactionID        sharedkernel.ID
	AccountID            sharedkernel.ID
	Amount               sharedkernel.Decimal
	Date                 time.Time
	CategoryID           sharedkernel.ID
	Party                string
	CounterpartAccountID sharedkernel.ID
}

// Expected is an Occurrence as Matching needs it: the Scheduled
// transaction's Account and matching window, the Occurrence's date and the
// term that produced it.
type Expected struct {
	AccountID sharedkernel.ID
	Date      time.Time
	Term      Term
	Window    int
}

// Accepts reports whether the Transaction is a candidate for the
// Occurrence (scheduled-transactions spec "Matching"): dated within the
// matching window of it, of the expected amount's sign and within its
// tolerance, and in the same Category or with the same Party (trimmed,
// ignoring case). For a Scheduled Transfer it is a leg on the Account
// naming the Counterpart Account, or a leg on the Counterpart Account
// naming the Account, with the opposite amount. Whether it is booked, not
// reversed and not Matched elsewhere is the caller's to know.
func (e Expected) Accepts(c Candidate) bool {
	_, _, ok := e.distance(c)

	return ok
}

// distance returns how far the Transaction is from the Occurrence, in days
// and in money, when it is a candidate.
func (e Expected) distance(c Candidate) (int, sharedkernel.Decimal, bool) {
	expected, ok := e.expectedOn(c)
	if !ok {
		return 0, sharedkernel.Decimal{}, false
	}

	days := daysBetween(DateOf(c.Date), DateOf(e.Date))
	off := c.Amount.Sub(expected).Abs()

	if days > e.Window || c.Amount.Sign() != expected.Sign() || off.GreaterThan(e.Term.Tolerance) {
		return 0, sharedkernel.Decimal{}, false
	}

	return days, off, true
}

// expectedOn returns the amount the Occurrence expects on the Transaction's
// Account; false when the Transaction is on the wrong Account, or names
// the wrong Category, Party or Counterpart Account.
func (e Expected) expectedOn(c Candidate) (sharedkernel.Decimal, bool) {
	t := e.Term

	if t.CounterpartAccountID != nil {
		counterpart := *t.CounterpartAccountID

		switch {
		case c.AccountID == e.AccountID && c.CounterpartAccountID == counterpart:
			return t.Amount, true
		case c.AccountID == counterpart && c.CounterpartAccountID == e.AccountID:
			return t.Amount.Neg(), true
		default:
			return sharedkernel.Decimal{}, false
		}
	}

	if c.AccountID != e.AccountID {
		return sharedkernel.Decimal{}, false
	}

	sameCategory := t.CategoryID != nil && c.CategoryID == *t.CategoryID
	sameParty := t.Party != "" && strings.EqualFold(strings.TrimSpace(c.Party), t.Party)

	return t.Amount, sameCategory || sameParty
}

// Accounts are the Accounts a candidate for the Occurrence can be on.
func (e Expected) Accounts() []sharedkernel.ID {
	if e.Term.CounterpartAccountID != nil {
		return []sharedkernel.ID{e.AccountID, *e.Term.CounterpartAccountID}
	}

	return []sharedkernel.ID{e.AccountID}
}

func daysBetween(a, b time.Time) int {
	d := int(a.Sub(b).Hours() / 24) //nolint:mnd // hours in a day

	if d < 0 {
		return -d
	}

	return d
}

// OccurrenceKey identifies an Occurrence: its Scheduled transaction and its
// date.
type OccurrenceKey struct {
	ScheduledTransactionID sharedkernel.ID
	Date                   time.Time
}

// OpenOccurrence is an unsettled Occurrence that can be suggested a Match.
type OpenOccurrence struct {
	Key      OccurrenceKey
	Expected Expected
}

// Suggest pairs each open Occurrence with at most one candidate, never
// using a Transaction twice (scheduled-transactions spec "Suggestions"):
// every pair of an Occurrence and a candidate it Accepts is ranked by date
// distance, then amount distance, then Transaction ID, and pairs are taken
// greedily. Candidates already Matched are the caller's to leave out.
func Suggest(open []OpenOccurrence, candidates []Candidate) map[OccurrenceKey]Candidate {
	byAccount := map[sharedkernel.ID][]Candidate{}
	for _, c := range candidates {
		byAccount[c.AccountID] = append(byAccount[c.AccountID], c)
	}

	for _, list := range byAccount {
		slices.SortFunc(list, func(a, b Candidate) int { return a.Date.Compare(b.Date) })
	}

	var pairs []suggestion
	for i, o := range open {
		pairs = append(pairs, o.pairs(i, byAccount)...)
	}

	slices.SortFunc(pairs, func(a, b suggestion) int {
		ka, kb := open[a.occurrence].Key, open[b.occurrence].Key

		return cmp.Or(cmp.Compare(a.days, b.days), a.off.Cmp(b.off),
			compareID(a.candidate.TransactionID, b.candidate.TransactionID),
			compareID(ka.ScheduledTransactionID, kb.ScheduledTransactionID), ka.Date.Compare(kb.Date))
	})

	out := map[OccurrenceKey]Candidate{}
	used := map[sharedkernel.ID]bool{}

	for _, p := range pairs {
		key := open[p.occurrence].Key
		if _, taken := out[key]; taken || used[p.candidate.TransactionID] {
			continue
		}

		out[key] = p.candidate
		used[p.candidate.TransactionID] = true
	}

	return out
}

// suggestion is a candidate for the open Occurrence at index occurrence,
// with its distances from it.
type suggestion struct {
	occurrence int
	candidate  Candidate
	days       int
	off        sharedkernel.Decimal
}

// pairs returns the Occurrence's candidates among byAccount, each Account's
// sorted by date: only those dated within its window are looked at.
func (o OpenOccurrence) pairs(index int, byAccount map[sharedkernel.ID][]Candidate) []suggestion {
	from := DateOf(o.Expected.Date).AddDate(0, 0, -o.Expected.Window)
	to := DateOf(o.Expected.Date).AddDate(0, 0, o.Expected.Window)

	var out []suggestion

	for _, account := range o.Expected.Accounts() {
		list := byAccount[account]
		start, _ := slices.BinarySearchFunc(list, from, func(c Candidate, d time.Time) int {
			return DateOf(c.Date).Compare(d)
		})

		for _, c := range list[start:] {
			if DateOf(c.Date).After(to) {
				break
			}

			if days, off, ok := o.Expected.distance(c); ok {
				out = append(out, suggestion{occurrence: index, candidate: c, days: days, off: off})
			}
		}
	}

	return out
}

func compareID(a, b sharedkernel.ID) int { return strings.Compare(a.String(), b.String()) }

// occurrenceOn returns the Occurrence the schedule produces on the date;
// false when it produces none.
func (s Schedule) occurrenceOn(date time.Time) (Occurrence, bool) {
	list := s.OccurrencesBetween(date, date)
	if len(list) == 0 {
		return Occurrence{}, false
	}

	return list[0], true
}

// ExpectedOn returns the Occurrence dated date as Matching needs it; false
// when the Scheduled transaction produces none on that date.
func (s ScheduledTransactionState) ExpectedOn(date time.Time) (Expected, bool) {
	o, ok := s.Schedule.occurrenceOn(DateOf(date))
	if !ok {
		return Expected{}, false
	}

	return Expected{AccountID: s.AccountID, Date: o.Date, Term: o.Term, Window: s.MatchingWindowDays}, true
}

type (
	// MatchOccurrence Matches the Occurrence dated Date to the Transaction.
	// Rows are the Transaction's booked Postings on the Accounts the
	// Occurrence can be Matched on, read by the application service: none
	// when it isn't booked there, is reversed or is a reversal.
	// MatchedElsewhere says it is Matched to another Occurrence.
	MatchOccurrence struct {
		Date             time.Time
		TransactionID    sharedkernel.ID
		Rows             []Candidate
		MatchedElsewhere bool
	}

	// UnmatchOccurrence Unmatches the Occurrence dated Date. For a
	// reversal, TransactionID is the reversed Transaction: the Occurrence
	// is Unmatched only while it is Matched to it.
	UnmatchOccurrence struct {
		Date          time.Time
		Reason        UnmatchReason
		TransactionID sharedkernel.ID
	}

	// SkipOccurrence Skips the Occurrence dated Date.
	SkipOccurrence struct {
		Date time.Time
	}

	// UnskipOccurrence undoes Skipping the Occurrence dated Date.
	UnskipOccurrence struct {
		Date time.Time
	}
)

func (MatchOccurrence) isScheduledTransactionCommand()   {}
func (UnmatchOccurrence) isScheduledTransactionCommand() {}
func (SkipOccurrence) isScheduledTransactionCommand()    {}
func (UnskipOccurrence) isScheduledTransactionCommand()  {}

type (
	// OccurrenceMatched is recorded when an Occurrence is Matched to a
	// Transaction.
	OccurrenceMatched struct {
		Date          time.Time       `json:"date"`
		TransactionID sharedkernel.ID `json:"transactionid"`
	}

	// OccurrenceUnmatched is recorded when an Occurrence's Match is
	// removed, by a member or by reversing its Transaction.
	OccurrenceUnmatched struct {
		Date   time.Time     `json:"date"`
		Reason UnmatchReason `json:"reason"`
	}

	// OccurrenceSkipped is recorded when a member Skips an Occurrence.
	OccurrenceSkipped struct {
		Date time.Time `json:"date"`
	}

	// OccurrenceUnskipped is recorded when a member undoes a Skip.
	OccurrenceUnskipped struct {
		Date time.Time `json:"date"`
	}
)

func (OccurrenceMatched) isScheduledTransactionEvent()   {}
func (OccurrenceUnmatched) isScheduledTransactionEvent() {}
func (OccurrenceSkipped) isScheduledTransactionEvent()   {}
func (OccurrenceUnskipped) isScheduledTransactionEvent() {}

// matchOccurrence checks, in order, that the Occurrence exists and is
// unsettled, that the Transaction isn't Matched elsewhere and that it is a
// candidate. Matching it to the Transaction it is already Matched to
// records nothing.
func matchOccurrence(s ScheduledTransactionState, c MatchOccurrence) ([]ScheduledTransactionEvent, error) {
	expected, ok := s.ExpectedOn(c.Date)
	if !ok {
		return nil, refusedMatch(MatchNoSuchOccurrence)
	}

	if st, settled := s.Settlement(expected.Date); settled {
		if st.Kind == SettlementMatched && st.TransactionID != nil && *st.TransactionID == c.TransactionID {
			return nil, nil
		}

		return nil, refusedMatch(MatchOccurrenceSettled)
	}

	if c.MatchedElsewhere {
		return nil, refusedMatch(MatchTransactionAlreadyMatched)
	}

	if !slices.ContainsFunc(c.Rows, func(r Candidate) bool { return r.TransactionID == c.TransactionID && expected.Accepts(r) }) {
		return nil, refusedMatch(MatchNotACandidate)
	}

	return []ScheduledTransactionEvent{OccurrenceMatched{Date: expected.Date, TransactionID: c.TransactionID}}, nil
}

// unmatchOccurrence records the Unmatch while the Occurrence is Matched
// (to the reversed Transaction, for a reversal); otherwise nothing.
func unmatchOccurrence(s ScheduledTransactionState, c UnmatchOccurrence) ([]ScheduledTransactionEvent, error) {
	date := DateOf(c.Date)

	if c.Reason != UnmatchedByReversal {
		if _, ok := s.ExpectedOn(date); !ok {
			return nil, refusedMatch(MatchNoSuchOccurrence)
		}
	}

	st, settled := s.Settlement(date)
	if !settled || st.Kind != SettlementMatched {
		return nil, nil
	}

	if c.Reason == UnmatchedByReversal && (st.TransactionID == nil || *st.TransactionID != c.TransactionID) {
		return nil, nil
	}

	return []ScheduledTransactionEvent{OccurrenceUnmatched{Date: date, Reason: c.Reason}}, nil
}

// skipOccurrence records the Skip of an unsettled Occurrence; Skipping it
// again records nothing, and a Matched one is refused.
func skipOccurrence(s ScheduledTransactionState, c SkipOccurrence) ([]ScheduledTransactionEvent, error) {
	expected, ok := s.ExpectedOn(c.Date)
	if !ok {
		return nil, refusedMatch(MatchNoSuchOccurrence)
	}

	if st, settled := s.Settlement(expected.Date); settled {
		if st.Kind == SettlementSkipped {
			return nil, nil
		}

		return nil, refusedMatch(MatchOccurrenceSettled)
	}

	return []ScheduledTransactionEvent{OccurrenceSkipped{Date: expected.Date}}, nil
}

// unskipOccurrence records the Unskip of a Skipped Occurrence; otherwise
// nothing.
func unskipOccurrence(s ScheduledTransactionState, c UnskipOccurrence) ([]ScheduledTransactionEvent, error) {
	expected, ok := s.ExpectedOn(c.Date)
	if !ok {
		return nil, refusedMatch(MatchNoSuchOccurrence)
	}

	if st, settled := s.Settlement(expected.Date); !settled || st.Kind != SettlementSkipped {
		return nil, nil
	}

	return []ScheduledTransactionEvent{OccurrenceUnskipped{Date: expected.Date}}, nil
}

// settle stores what happened to the Occurrence, keeping the settlements
// by date. Any settlement marks the Scheduled transaction ever settled.
func (s ScheduledTransactionState) settle(st Settlement) ScheduledTransactionState {
	s = s.unsettle(st.Date)
	s.Settlements = append(s.Settlements, st)
	slices.SortFunc(s.Settlements, func(a, b Settlement) int { return a.Date.Compare(b.Date) })
	s.EverSettled = true

	return s
}

// unsettle removes what is stored for the Occurrence dated date.
func (s ScheduledTransactionState) unsettle(date time.Time) ScheduledTransactionState {
	s.Settlements = slices.DeleteFunc(slices.Clone(s.Settlements), func(st Settlement) bool { return st.Date.Equal(date) })

	return s
}
