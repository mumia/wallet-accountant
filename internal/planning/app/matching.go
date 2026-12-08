package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// The limits of the Occurrence reads and of confirm all
// (scheduled-transactions spec "Views and commands").
const (
	// DefaultUpcomingDays is how far ahead the Household's Occurrences list
	// UPCOMING ones when the request doesn't say.
	DefaultUpcomingDays = 30
	// MaxUpcomingMonths is the furthest ahead they can be listed.
	MaxUpcomingMonths = 12
	// MaxConfirmations is the most Matches one confirm all confirms.
	MaxConfirmations = 100
)

var (
	// ErrInvalidUntil is returned for listing the Household's Occurrences
	// up to a date before today or more than 12 months ahead.
	ErrInvalidUntil = errors.New("invalid until")
	// ErrTooManyConfirmations is returned for confirming more than 100
	// Matches at once.
	ErrTooManyConfirmations = errors.New("too many confirmations")
)

// BookedTransaction is a booked Transaction's Posting on an Account, as
// Planning reads it from the Ledger: CategoryID is the Category on the
// other side, CounterpartAccountID the other Account of a Transfer leg and
// MatchID that leg's Match (each uuid.Nil when there's none), with
// MatchInseparable saying Unmatching it is refused, and
// ImportedTransactionID the Imported transaction whose Accept recorded it.
type BookedTransaction struct {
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
	CounterpartAccountID  uuid.UUID
	MatchID               uuid.UUID
	CreatedByTransfer     bool
	MatchInseparable      bool
}

func (b BookedTransaction) candidate() domain.Candidate {
	return domain.Candidate{
		TransactionID: b.ID, AccountID: b.AccountID, Amount: b.Amount, Date: b.TransactionDate,
		CategoryID: b.CategoryID, Party: b.Party, CounterpartAccountID: b.CounterpartAccountID,
	}
}

// LedgerTransactions is the Ledger port Planning reads Matching's
// candidates through.
type LedgerTransactions interface {
	// BookedTransactions returns the Postings, on the Accounts, of the
	// Transactions dated (Transaction date) from from to to, both included,
	// that are neither reversed nor a reversal, in the Household the
	// transaction is set to.
	BookedTransactions(ctx context.Context, tx *eventstore.Tx, accounts []uuid.UUID, from, to time.Time,
	) ([]BookedTransaction, error)
}

// Match Matches the Occurrence dated date to the Transaction, which must be
// a candidate for it (consistency map: Match Occurrence). Any candidate can
// be Matched, not only the suggested one, and closed months don't matter.
func (s *ScheduledTransactions) Match(ctx context.Context, household, id uuid.UUID, date time.Time,
	transaction uuid.UUID,
) (OccurrenceView, error) {
	var out OccurrenceView

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		var err error

		out, err = s.match(ctx, tx, id, date, transaction)

		return err
	})
	if err != nil {
		return OccurrenceView{}, fmt.Errorf("match occurrence %s of %s: %w", date.Format(time.DateOnly), id, err)
	}

	return out, nil
}

// match reads the Transaction's booked Postings within the Occurrence's
// window and whether it is Matched elsewhere, and hands them to the
// Decider. A Transaction Matched meanwhile by another confirm is refused
// by the occurrence_settlements unique index.
func (s *ScheduledTransactions) match(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, date time.Time,
	transaction uuid.UUID,
) (OccurrenceView, error) {
	state, err := s.live(ctx, tx, id)
	if err != nil {
		return OccurrenceView{}, err
	}

	cmd := domain.MatchOccurrence{Date: date, TransactionID: transaction}

	if expected, ok := state.ExpectedOn(date); ok {
		window := expected.Window

		rows, err := s.transactions.BookedTransactions(ctx, tx, expected.Accounts(),
			expected.Date.AddDate(0, 0, -window), expected.Date.AddDate(0, 0, window))
		if err != nil {
			return OccurrenceView{}, err //nolint:wrapcheck // the port's error
		}

		for _, r := range rows {
			if r.ID == transaction {
				cmd.Rows = append(cmd.Rows, r.candidate())
			}
		}

		matches, err := s.reader.MatchesOf(ctx, tx, []uuid.UUID{transaction})
		if err != nil {
			return OccurrenceView{}, err //nolint:wrapcheck // the adapter's error
		}

		if m, ok := matches[transaction]; ok {
			cmd.MatchedElsewhere = m.ScheduledTransactionID != id || !m.Date.Equal(expected.Date)
		}
	}

	return s.settle(ctx, tx, id, date, cmd)
}

// Unmatch removes the Occurrence's Match, so it goes back to its
// date-derived state (consistency map: Unmatch Occurrence). An Occurrence
// that isn't Matched records nothing.
func (s *ScheduledTransactions) Unmatch(ctx context.Context, household, id uuid.UUID, date time.Time) error {
	_, err := s.occurrenceCommand(ctx, household, id, date,
		domain.UnmatchOccurrence{Date: date, Reason: domain.UnmatchedByUser})
	if err != nil {
		return fmt.Errorf("unmatch occurrence %s of %s: %w", date.Format(time.DateOnly), id, err)
	}

	return nil
}

// Skip Skips the Occurrence (consistency map: Skip Occurrence). Skipping it
// again records nothing; a Matched one is refused.
func (s *ScheduledTransactions) Skip(ctx context.Context, household, id uuid.UUID, date time.Time,
) (OccurrenceView, error) {
	out, err := s.occurrenceCommand(ctx, household, id, date, domain.SkipOccurrence{Date: date})
	if err != nil {
		return OccurrenceView{}, fmt.Errorf("skip occurrence %s of %s: %w", date.Format(time.DateOnly), id, err)
	}

	return out, nil
}

// Unskip undoes a Skip, so the Occurrence is expected again (consistency
// map: Unskip Occurrence). An Occurrence that isn't Skipped records
// nothing.
func (s *ScheduledTransactions) Unskip(ctx context.Context, household, id uuid.UUID, date time.Time) error {
	_, err := s.occurrenceCommand(ctx, household, id, date, domain.UnskipOccurrence{Date: date})
	if err != nil {
		return fmt.Errorf("unskip occurrence %s of %s: %w", date.Format(time.DateOnly), id, err)
	}

	return nil
}

// occurrenceCommand runs the command on the live Scheduled transaction in
// its own transaction and returns the Occurrence as it now is.
func (s *ScheduledTransactions) occurrenceCommand(ctx context.Context, household, id uuid.UUID, date time.Time,
	cmd domain.ScheduledTransactionCommand,
) (OccurrenceView, error) {
	var out OccurrenceView

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		if _, err := s.live(ctx, tx, id); err != nil {
			return err
		}

		var err error

		out, err = s.settle(ctx, tx, id, date, cmd)

		return err
	})

	return out, err //nolint:wrapcheck // wrapped by the callers
}

// settle runs the command and returns the Occurrence dated date as it now
// is, without a suggestion.
func (s *ScheduledTransactions) settle(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, date time.Time,
	cmd domain.ScheduledTransactionCommand,
) (OccurrenceView, error) {
	res, err := s.aggregate.Execute(ctx, tx, id, cmd)
	if err != nil {
		return OccurrenceView{}, err //nolint:wrapcheck // the Decider's refusal or the runtime's error
	}

	views := occurrenceViews(ScheduledTransaction{ID: id, ScheduledTransactionState: res.State},
		res.State.Schedule.OccurrencesBetween(date, date), tx.Now(), nil)
	if len(views) == 0 {
		return OccurrenceView{}, &domain.InvalidOccurrenceMatchError{Reason: domain.MatchNoSuchOccurrence}
	}

	return views[0], nil
}

// MatchRequest is one Match a member confirms: the Occurrence, by its
// Scheduled transaction and date, and the Transaction.
type MatchRequest struct {
	ScheduledTransactionID uuid.UUID
	Date                   time.Time
	TransactionID          uuid.UUID
}

// MatchOutcome is what came of confirming one Match.
type MatchOutcome string

// The outcomes of a confirmed Match: MATCHED, NOT_FOUND for a Scheduled
// transaction that doesn't exist or was deleted, or the refusal's reason.
const (
	OutcomeMatched  MatchOutcome = "MATCHED"
	OutcomeNotFound MatchOutcome = "NOT_FOUND"
)

// ConfirmedMatch is a confirmed Match and its outcome.
type ConfirmedMatch struct {
	MatchRequest

	Outcome MatchOutcome
}

// ConfirmMatches confirms each Match in its own transaction, so one stale
// suggestion doesn't block the rest, and reports each one's outcome
// (consistency map: Confirm all Matches). At most 100 at once.
func (s *ScheduledTransactions) ConfirmMatches(ctx context.Context, household uuid.UUID, items []MatchRequest,
) ([]ConfirmedMatch, error) {
	if len(items) > MaxConfirmations {
		return nil, ErrTooManyConfirmations
	}

	out := make([]ConfirmedMatch, 0, len(items))

	for _, item := range items {
		_, err := s.Match(ctx, household, item.ScheduledTransactionID, item.Date, item.TransactionID)

		outcome := OutcomeMatched

		if refused, ok := errors.AsType[*domain.InvalidOccurrenceMatchError](err); ok {
			outcome = MatchOutcome(refused.Reason)
		} else if errors.Is(err, domain.ErrScheduledTransactionNotFound) {
			outcome = OutcomeNotFound
		} else if err != nil {
			return nil, fmt.Errorf("confirm matches: %w", err)
		}

		out = append(out, ConfirmedMatch{MatchRequest: item, Outcome: outcome})
	}

	return out, nil
}

// ListOccurrences lists every OVERDUE and DUE Occurrence of the
// Household's Scheduled transactions, and the UPCOMING ones up to until
// (today + 30 days when nil, at most 12 months ahead), each with its
// suggested Match, by date, then name.
func (s *ScheduledTransactions) ListOccurrences(ctx context.Context, household uuid.UUID, until *time.Time,
) ([]OccurrenceView, error) {
	var out []OccurrenceView

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		today := domain.DateOf(tx.Now())

		last := today.AddDate(0, 0, DefaultUpcomingDays)
		if until != nil {
			last = domain.DateOf(*until)
		}

		if last.Before(today) || last.After(today.AddDate(0, MaxUpcomingMonths, 0)) {
			return ErrInvalidUntil
		}

		list, err := s.reader.ScheduledTransactions(ctx, tx, nil)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		suggested, err := s.suggestionsFor(ctx, tx, list, today)
		if err != nil {
			return err
		}

		for _, st := range list {
			for _, v := range occurrenceViews(st, st.Schedule.OccurrencesBetween(st.Schedule.Start(), last), today,
				suggested) {
				if v.State != domain.StateMatched && v.State != domain.StateSkipped {
					out = append(out, v)
				}
			}
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list occurrences: %w", err)
	}

	slices.SortFunc(out, func(a, b OccurrenceView) int {
		return cmp.Or(a.Date.Compare(b.Date), strings.Compare(nameKey(a.Name), nameKey(b.Name)),
			compareIDs(a.ScheduledTransactionID, b.ScheduledTransactionID))
	})

	return out, nil
}

// suggestions works out the suggested Match of every unsettled Occurrence
// of the Household's Scheduled transactions.
func (s *ScheduledTransactions) suggestions(ctx context.Context, tx *eventstore.Tx, now time.Time,
) (map[domain.OccurrenceKey]BookedTransaction, error) {
	list, err := s.reader.ScheduledTransactions(ctx, tx, nil)
	if err != nil {
		return nil, err //nolint:wrapcheck // the adapter's error
	}

	return s.suggestionsFor(ctx, tx, list, now)
}

// suggestionsFor works out, when read, the suggested Match of every
// unsettled Occurrence of the Scheduled transactions
// (scheduled-transactions spec "Suggestions"). Every one competes, so both
// Occurrence lists suggest the same: those dated from the start up to the
// widest window after today, since a booked Transaction is never dated
// after today. Transactions already Matched are left out.
func (s *ScheduledTransactions) suggestionsFor(ctx context.Context, tx *eventstore.Tx,
	list []ScheduledTransaction, now time.Time,
) (map[domain.OccurrenceKey]BookedTransaction, error) {
	horizon := domain.DateOf(now).AddDate(0, 0, domain.MaxMatchingWindowDays)

	var (
		open     []domain.OpenOccurrence
		earliest time.Time
	)

	accounts := map[uuid.UUID]bool{}
	matched := map[uuid.UUID]bool{}

	for _, st := range list {
		for _, settled := range st.Settlements {
			if settled.TransactionID != nil {
				matched[*settled.TransactionID] = true
			}
		}

		for _, o := range st.Schedule.OccurrencesBetween(st.Schedule.Start(), horizon) {
			if _, settled := st.Settlement(o.Date); settled {
				continue
			}

			e, _ := st.ExpectedOn(o.Date)
			open = append(open, domain.OpenOccurrence{
				Key: domain.OccurrenceKey{ScheduledTransactionID: st.ID, Date: o.Date}, Expected: e,
			})

			for _, a := range e.Accounts() {
				accounts[a] = true
			}

			if earliest.IsZero() || o.Date.Before(earliest) {
				earliest = o.Date
			}
		}
	}

	if len(open) == 0 {
		return nil, nil
	}

	widest := domain.MaxMatchingWindowDays

	rows, err := s.transactions.BookedTransactions(ctx, tx, keys(accounts), earliest.AddDate(0, 0, -widest),
		horizon.AddDate(0, 0, widest))
	if err != nil {
		return nil, err //nolint:wrapcheck // the port's error
	}

	type posting struct{ transaction, account uuid.UUID }

	byPosting := make(map[posting]BookedTransaction, len(rows))
	candidates := make([]domain.Candidate, 0, len(rows))

	for _, r := range rows {
		if matched[r.ID] {
			continue
		}

		byPosting[posting{r.ID, r.AccountID}] = r
		candidates = append(candidates, r.candidate())
	}

	out := map[domain.OccurrenceKey]BookedTransaction{}
	for key, c := range domain.Suggest(open, candidates) {
		out[key] = byPosting[posting{c.TransactionID, c.AccountID}]
	}

	return out, nil
}

func keys(set map[uuid.UUID]bool) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(set))
	for k := range set {
		out = append(out, k)
	}

	slices.SortFunc(out, compareIDs)

	return out
}

// OccurrenceReversals Unmatches the Occurrence a reversed Transaction was
// Matched to (scheduled-transactions spec "Reversal").
type OccurrenceReversals struct {
	aggregate ScheduledTransactionAggregate
	reader    ScheduledTransactionReader
}

// NewOccurrenceReversals returns the service the planning.occurrence-unmatch
// handler runs.
func NewOccurrenceReversals(aggregate ScheduledTransactionAggregate, reader ScheduledTransactionReader,
) *OccurrenceReversals {
	return &OccurrenceReversals{aggregate: aggregate, reader: reader}
}

// Reversed records, in the handler's transaction, occurrence.unmatched
// (REVERSED) for the Occurrence the reversed Transaction is Matched to, if
// there is one (consistency map: Reverse Transaction, deferred).
func (r *OccurrenceReversals) Reversed(ctx context.Context, tx *eventstore.Tx, transaction uuid.UUID) error {
	matches, err := r.reader.MatchesOf(ctx, tx, []uuid.UUID{transaction})
	if err != nil {
		return err //nolint:wrapcheck // the adapter's error
	}

	m, ok := matches[transaction]
	if !ok {
		return nil
	}

	_, err = r.aggregate.Execute(ctx, tx, m.ScheduledTransactionID, domain.UnmatchOccurrence{
		Date: m.Date, Reason: domain.UnmatchedByReversal, TransactionID: transaction,
	})
	if err != nil {
		return fmt.Errorf("unmatch the occurrence of reversed transaction %s: %w", transaction, err)
	}

	return nil
}

// OccurrenceMatches reads which Occurrence Transactions are Matched to,
// for the Match badge on the Ledger's Transaction reads.
type OccurrenceMatches struct {
	reader ScheduledTransactionReader
}

// NewOccurrenceMatches returns the Match badge reads.
func NewOccurrenceMatches(reader ScheduledTransactionReader) *OccurrenceMatches {
	return &OccurrenceMatches{reader: reader}
}

// Of returns, in the caller's transaction, the Occurrence each of the
// Transactions is Matched to; one Matched to none is absent.
func (m *OccurrenceMatches) Of(ctx context.Context, tx *eventstore.Tx, transactions []uuid.UUID,
) (map[uuid.UUID]OccurrenceMatch, error) {
	return m.reader.MatchesOf(ctx, tx, transactions) //nolint:wrapcheck // the adapter's error
}
