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

// Stream type and event types of the ScheduledTransaction aggregate
// (ADR-0015).
const (
	ScheduledTransactionStreamType  = "planning.scheduledtransaction"
	ScheduledTransactionCreatedType = "io.walletaccountant.planning.scheduledtransaction.created.v1"
	ScheduledTransactionChangedType = "io.walletaccountant.planning.scheduledtransaction.changed.v1"
	ScheduledTransactionUpdatedType = "io.walletaccountant.planning.scheduledtransaction.updated.v1"
	ScheduledTransactionDeletedType = "io.walletaccountant.planning.scheduledtransaction.deleted.v1"
	OccurrenceMatchedType           = "io.walletaccountant.planning.occurrence.matched.v1"
	OccurrenceUnmatchedType         = "io.walletaccountant.planning.occurrence.unmatched.v1"
	OccurrenceSkippedType           = "io.walletaccountant.planning.occurrence.skipped.v1"
	OccurrenceUnskippedType         = "io.walletaccountant.planning.occurrence.unskipped.v1"
)

// MaxOccurrenceRangeMonths is the longest range one Scheduled
// transaction's Occurrences are listed over.
const MaxOccurrenceRangeMonths = 24

var (
	// ErrAccountNotFound is returned for an Account that isn't the
	// Household's.
	ErrAccountNotFound = errors.New("account not found")
	// ErrInvalidOccurrenceRange is returned for a range of Occurrences
	// that ends before it starts, or spans more than 24 months.
	ErrInvalidOccurrenceRange = errors.New("invalid occurrence range")
)

// AccountKind is what sort of place an Account is, as Planning needs it.
type AccountKind string

// The Account kinds.
const (
	AccountBank         AccountKind = "BANK_ACCOUNT"
	AccountCreditCard   AccountKind = "CREDIT_CARD"
	AccountLoan         AccountKind = "LOAN"
	AccountCryptoWallet AccountKind = "CRYPTO_WALLET"
	AccountCash         AccountKind = "CASH"
)

// Account is one of the Household's Accounts, as Planning needs it.
// Balance is its booked balance today; nil while it awaits its first
// Statement import.
type Account struct {
	ID       uuid.UUID
	Kind     AccountKind
	Currency sharedkernel.Currency
	Balance  *sharedkernel.Decimal
}

// LedgerAccounts is the Ledger port Planning reads Accounts through.
type LedgerAccounts interface {
	// Account returns the Account of the Household the transaction is set
	// to; ErrAccountNotFound when it isn't the Household's.
	Account(ctx context.Context, tx *eventstore.Tx, account uuid.UUID) (Account, error)
	// Accounts returns every Account of the Household the transaction is
	// set to, in the order they were added.
	Accounts(ctx context.Context, tx *eventstore.Tx) ([]Account, error)
}

// ScheduledTransactionAggregate is the ScheduledTransaction Decider wired
// to the runtime.
type ScheduledTransactionAggregate = eventstore.Aggregate[domain.ScheduledTransactionState,
	domain.ScheduledTransactionCommand, domain.ScheduledTransactionEvent]

// NewScheduledTransactionAggregate wires the ScheduledTransaction Decider
// to its fold store.
func NewScheduledTransactionAggregate(folds eventstore.FoldStore[domain.ScheduledTransactionState],
) ScheduledTransactionAggregate {
	codec := eventstore.NewCodec[domain.ScheduledTransactionEvent](Source)
	eventstore.Register[domain.ScheduledTransactionEvent, domain.ScheduledTransactionCreated](codec,
		ScheduledTransactionCreatedType)
	eventstore.Register[domain.ScheduledTransactionEvent, domain.ScheduledTransactionChanged](codec,
		ScheduledTransactionChangedType)
	eventstore.Register[domain.ScheduledTransactionEvent, domain.ScheduledTransactionUpdated](codec,
		ScheduledTransactionUpdatedType)
	eventstore.Register[domain.ScheduledTransactionEvent, domain.ScheduledTransactionDeleted](codec,
		ScheduledTransactionDeletedType)
	eventstore.Register[domain.ScheduledTransactionEvent, domain.OccurrenceMatched](codec, OccurrenceMatchedType)
	eventstore.Register[domain.ScheduledTransactionEvent, domain.OccurrenceUnmatched](codec, OccurrenceUnmatchedType)
	eventstore.Register[domain.ScheduledTransactionEvent, domain.OccurrenceSkipped](codec, OccurrenceSkippedType)
	eventstore.Register[domain.ScheduledTransactionEvent, domain.OccurrenceUnskipped](codec, OccurrenceUnskippedType)

	return ScheduledTransactionAggregate{
		StreamType:        ScheduledTransactionStreamType,
		Decider:           domain.ScheduledTransaction,
		Codec:             codec,
		Folds:             folds,
		FoldSchemaVersion: 1,
	}
}

// ScheduledTransaction is a Scheduled transaction as the API sees it. Next
// is the date of its first Occurrence on or after today, when it has one.
type ScheduledTransaction struct {
	ID uuid.UUID
	domain.ScheduledTransactionState

	Next *time.Time
}

// ScheduledTransactionReader reads the Household's Scheduled transaction
// folds.
type ScheduledTransactionReader interface {
	// ScheduledTransactions returns the Household's Scheduled transactions
	// that aren't deleted, in any order: only those on the Account, or with
	// it as their Counterpart Account, when account isn't nil.
	ScheduledTransactions(ctx context.Context, tx *eventstore.Tx, account *uuid.UUID) ([]ScheduledTransaction, error)
	// MatchesOf returns the Occurrence each of the Transactions is Matched
	// to; a Transaction Matched to none is absent.
	MatchesOf(ctx context.Context, tx *eventstore.Tx, transactions []uuid.UUID) (map[uuid.UUID]OccurrenceMatch, error)
}

// OccurrenceMatch is the Occurrence a Transaction is Matched to: its
// Scheduled transaction, that one's name, and its date.
type OccurrenceMatch struct {
	ScheduledTransactionID uuid.UUID
	Name                   string
	Date                   time.Time
}

// TermInput is a term as a request gives it.
type TermInput struct {
	From                 time.Time
	Amount               domain.Money
	Tolerance            *domain.Money
	CategoryID           *uuid.UUID
	CounterpartAccountID *uuid.UUID
	Party                string
	Recurrence           domain.Recurrence
}

// NewScheduledTransaction is the request to create a Scheduled transaction:
// its first term's From is the start date.
type NewScheduledTransaction struct {
	Name               string
	AccountID          uuid.UUID
	Term               TermInput
	End                *time.Time
	Occurrences        *int
	MatchingWindowDays *int
}

// ScheduledTransactionUpdate changes what isn't dated, each when given.
// SetEnd says End is given; a nil End then removes the end.
type ScheduledTransactionUpdate struct {
	Name               *string
	MatchingWindowDays *int
	SetEnd             bool
	End                *time.Time
}

// ScheduledCursor is where a page of Scheduled transactions starts: just
// after this one, by name (lower case), then ID.
type ScheduledCursor struct {
	NameKey string
	ID      uuid.UUID
}

// ScheduledPage is a page of Scheduled transactions; Next is nil on the
// last page.
type ScheduledPage struct {
	Items []ScheduledTransaction
	Next  *ScheduledCursor
}

// OccurrenceView is one Occurrence of a Scheduled transaction, as the API
// lists it. Currency is the Account's; CounterpartAccountID is its term's,
// for a Scheduled Transfer; TransactionID names the Transaction a MATCHED
// one is Matched to, and Suggestion the Transaction suggested for an
// unsettled one, when there is one.
type OccurrenceView struct {
	ScheduledTransactionID uuid.UUID
	Name                   string
	AccountID              uuid.UUID
	CounterpartAccountID   *uuid.UUID
	Currency               string
	Date                   time.Time
	Expected               sharedkernel.Decimal
	Tolerance              sharedkernel.Decimal
	State                  domain.OccurrenceState
	TransactionID          *uuid.UUID
	Suggestion             *BookedTransaction
}

// ScheduledTransactions manages a Household's Scheduled transactions and
// works out their Occurrences (scheduled-transactions spec).
type ScheduledTransactions struct {
	scope        HouseholdScope
	ledger       Ledger
	accounts     LedgerAccounts
	transactions LedgerTransactions
	aggregate    ScheduledTransactionAggregate
	reader       ScheduledTransactionReader
}

// NewScheduledTransactions returns the Scheduled transactions service.
func NewScheduledTransactions(scope HouseholdScope, ledger Ledger, accounts LedgerAccounts,
	transactions LedgerTransactions, aggregate ScheduledTransactionAggregate, reader ScheduledTransactionReader,
) *ScheduledTransactions {
	return &ScheduledTransactions{
		scope: scope, ledger: ledger, accounts: accounts, transactions: transactions, aggregate: aggregate,
		reader: reader,
	}
}

// Create creates a Scheduled transaction (consistency map: Create Scheduled
// transaction). The Account must be the Household's, and the Category one
// of its Income or Expense Categories; the Decider checks the rest.
func (s *ScheduledTransactions) Create(ctx context.Context, household uuid.UUID, req NewScheduledTransaction,
) (ScheduledTransaction, error) {
	id, err := sharedkernel.NewID()
	if err != nil {
		return ScheduledTransaction{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	var out ScheduledTransaction

	err = s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		account, err := s.accounts.Account(ctx, tx, req.AccountID)
		if err != nil {
			return err //nolint:wrapcheck // the port's error
		}

		term, err := s.term(ctx, tx, req.Term, account.ID)
		if err != nil {
			return err
		}

		res, err := s.aggregate.Execute(ctx, tx, id, domain.CreateScheduledTransaction{
			Name: req.Name, Account: accountFacts(account), Term: term, End: req.End, Occurrences: req.Occurrences,
			MatchingWindowDays: req.MatchingWindowDays,
		})
		if err != nil {
			return err //nolint:wrapcheck // the Decider's refusal or the runtime's error
		}

		out = withNext(ScheduledTransaction{ID: id, ScheduledTransactionState: res.State}, tx.Now())

		return nil
	})
	if err != nil {
		return ScheduledTransaction{}, fmt.Errorf("create scheduled transaction: %w", err)
	}

	return out, nil
}

// Change gives the Scheduled transaction a new term from its date on,
// replacing every later term (consistency map: Change Scheduled
// transaction). Changing nothing records nothing.
func (s *ScheduledTransactions) Change(ctx context.Context, household, id uuid.UUID, req TermInput,
) (ScheduledTransaction, error) {
	var out ScheduledTransaction

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		current, err := s.live(ctx, tx, id)
		if err != nil {
			return err
		}

		account, err := s.accounts.Account(ctx, tx, current.AccountID)
		if err != nil {
			return err //nolint:wrapcheck // the port's error
		}

		term, err := s.term(ctx, tx, req, account.ID)
		if err != nil {
			return err
		}

		res, err := s.aggregate.Execute(ctx, tx, id,
			domain.ChangeScheduledTransaction{Account: accountFacts(account), Term: term})
		if err != nil {
			return err //nolint:wrapcheck // the Decider's refusal or the runtime's error
		}

		out = withNext(ScheduledTransaction{ID: id, ScheduledTransactionState: res.State}, tx.Now())

		return nil
	})
	if err != nil {
		return ScheduledTransaction{}, fmt.Errorf("change scheduled transaction %s: %w", id, err)
	}

	return out, nil
}

// Update changes the name, the matching window or the end date
// (consistency map: Update Scheduled transaction).
func (s *ScheduledTransactions) Update(ctx context.Context, household, id uuid.UUID, req ScheduledTransactionUpdate,
) (ScheduledTransaction, error) {
	var out ScheduledTransaction

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		res, err := s.aggregate.Execute(ctx, tx, id, domain.UpdateScheduledTransaction(req))
		if err != nil {
			return err //nolint:wrapcheck // the Decider's refusal or the runtime's error
		}

		out = withNext(ScheduledTransaction{ID: id, ScheduledTransactionState: res.State}, tx.Now())

		return nil
	})
	if err != nil {
		return ScheduledTransaction{}, fmt.Errorf("update scheduled transaction %s: %w", id, err)
	}

	return out, nil
}

// Delete deletes the Scheduled transaction, unless one of its Occurrences
// was ever Matched or Skipped (consistency map: Delete Scheduled
// transaction).
func (s *ScheduledTransactions) Delete(ctx context.Context, household, id uuid.UUID) error {
	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		_, err := s.aggregate.Execute(ctx, tx, id, domain.DeleteScheduledTransaction{})

		return err //nolint:wrapcheck // the Decider's refusal or the runtime's error
	})
	if err != nil {
		return fmt.Errorf("delete scheduled transaction %s: %w", id, err)
	}

	return nil
}

// Get returns the Scheduled transaction; one never created, deleted or
// another Household's is domain.ErrScheduledTransactionNotFound.
func (s *ScheduledTransactions) Get(ctx context.Context, household, id uuid.UUID) (ScheduledTransaction, error) {
	var out ScheduledTransaction

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		state, err := s.live(ctx, tx, id)
		if err != nil {
			return err
		}

		out = withNext(ScheduledTransaction{ID: id, ScheduledTransactionState: state}, tx.Now())

		return nil
	})
	if err != nil {
		return ScheduledTransaction{}, fmt.Errorf("get scheduled transaction %s: %w", id, err)
	}

	return out, nil
}

// List returns a page of the Household's Scheduled transactions, by name:
// only those on the Account, or with it as their Counterpart Account, when
// account isn't nil.
func (s *ScheduledTransactions) List(ctx context.Context, household uuid.UUID, account *uuid.UUID,
	after *ScheduledCursor, limit int,
) (ScheduledPage, error) {
	var page ScheduledPage

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		list, err := s.reader.ScheduledTransactions(ctx, tx, account)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		page = scheduledPage(list, after, limit)

		for i := range page.Items {
			page.Items[i] = withNext(page.Items[i], tx.Now())
		}

		return nil
	})
	if err != nil {
		return ScheduledPage{}, fmt.Errorf("list scheduled transactions: %w", err)
	}

	return page, nil
}

// Occurrences lists the Scheduled transaction's Occurrences dated from
// from to until, both included, in every state.
func (s *ScheduledTransactions) Occurrences(ctx context.Context, household, id uuid.UUID, from, until time.Time,
) ([]OccurrenceView, error) {
	from, until = domain.DateOf(from), domain.DateOf(until)
	if until.Before(from) || until.After(from.AddDate(0, MaxOccurrenceRangeMonths, 0)) {
		return nil, ErrInvalidOccurrenceRange
	}

	var out []OccurrenceView

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		state, err := s.live(ctx, tx, id)
		if err != nil {
			return err
		}

		suggested, err := s.suggestions(ctx, tx, tx.Now())
		if err != nil {
			return err
		}

		out = occurrenceViews(ScheduledTransaction{ID: id, ScheduledTransactionState: state},
			state.Schedule.OccurrencesBetween(from, until), tx.Now(), suggested)

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list occurrences of %s: %w", id, err)
	}

	return out, nil
}

// occurrenceViews shows the Occurrences of the Scheduled transaction with
// their states on today, and their suggested Matches.
func occurrenceViews(st ScheduledTransaction, occurrences []domain.Occurrence, today time.Time,
	suggested map[domain.OccurrenceKey]BookedTransaction,
) []OccurrenceView {
	out := make([]OccurrenceView, 0, len(occurrences))

	for _, o := range occurrences {
		v := OccurrenceView{
			ScheduledTransactionID: st.ID, Name: st.Name, AccountID: st.AccountID, Currency: st.Currency,
			CounterpartAccountID: o.Term.CounterpartAccountID, Date: o.Date, Expected: o.Term.Amount,
			Tolerance: o.Term.Tolerance, State: st.StateOf(o.Date, today),
		}

		if settled, ok := st.Settlement(o.Date); ok && settled.Kind == domain.SettlementMatched {
			v.TransactionID = settled.TransactionID
		}

		if b, ok := suggested[domain.OccurrenceKey{ScheduledTransactionID: st.ID, Date: o.Date}]; ok {
			v.Suggestion = &b
		}

		out = append(out, v)
	}

	return out
}

// live loads the Scheduled transaction's fold; one never created or
// deleted is domain.ErrScheduledTransactionNotFound.
func (s *ScheduledTransactions) live(ctx context.Context, tx *eventstore.Tx, id uuid.UUID,
) (domain.ScheduledTransactionState, error) {
	fold, _, err := s.aggregate.Folds.Load(ctx, tx, id)
	if err != nil {
		return domain.ScheduledTransactionState{}, err //nolint:wrapcheck // the adapter's error
	}

	if !fold.State.Live() {
		return domain.ScheduledTransactionState{}, domain.ErrScheduledTransactionNotFound
	}

	return fold.State, nil
}

// term reads the term's Category, which must be one of the Household's
// Income or Expense Categories, or its Counterpart Account, which must be
// one of the Household's Accounts (UNKNOWN_ACCOUNT), and returns the term
// for the Decider. Given both, neither is read: the Decider refuses them.
func (s *ScheduledTransactions) term(ctx context.Context, tx *eventstore.Tx, in TermInput, account uuid.UUID,
) (domain.TermRequest, error) {
	out := domain.TermRequest{
		From: in.From, Amount: in.Amount, Tolerance: in.Tolerance, Party: in.Party, Recurrence: in.Recurrence,
	}

	switch {
	case in.CategoryID != nil && in.CounterpartAccountID != nil:
		out.Category = &domain.CategoryFacts{ID: *in.CategoryID}
		out.Counterpart = &domain.AccountFacts{ID: *in.CounterpartAccountID}

		return out, nil
	case in.CounterpartAccountID != nil:
		counterpart, err := s.counterpart(ctx, tx, *in.CounterpartAccountID, account)
		if err != nil {
			return domain.TermRequest{}, err
		}

		out.Counterpart = &counterpart

		return out, nil
	case in.CategoryID == nil:
		return out, nil
	}

	categories, err := s.ledger.Categories(ctx, tx)
	if err != nil {
		return domain.TermRequest{}, err //nolint:wrapcheck // the port's error
	}

	i := slices.IndexFunc(categories, func(c Category) bool { return c.ID == *in.CategoryID })

	switch {
	case i < 0:
		return domain.TermRequest{}, ErrCategoryNotFound
	case categories[i].Kind == CategoryInternal:
		return domain.TermRequest{}, ErrInternalCategory
	}

	out.Category = &domain.CategoryFacts{ID: *in.CategoryID, Income: categories[i].Kind == CategoryIncome}

	return out, nil
}

// counterpart reads a Scheduled Transfer's Counterpart Account; one that
// isn't the Household's is refused as UNKNOWN_ACCOUNT. The Account itself
// isn't read again: the Decider refuses it as SAME_ACCOUNT.
func (s *ScheduledTransactions) counterpart(ctx context.Context, tx *eventstore.Tx, id, account uuid.UUID,
) (domain.AccountFacts, error) {
	if id == account {
		return domain.AccountFacts{ID: id}, nil
	}

	a, err := s.accounts.Account(ctx, tx, id)
	if errors.Is(err, ErrAccountNotFound) {
		return domain.AccountFacts{}, &domain.InvalidScheduledTransactionError{Reason: domain.ScheduledUnknownAccount}
	}

	if err != nil {
		return domain.AccountFacts{}, err //nolint:wrapcheck // the port's error
	}

	return accountFacts(a), nil
}

// accountFacts is what the Decider needs of the Account: loans and crypto
// wallets can't be in a Transfer yet.
func accountFacts(a Account) domain.AccountFacts {
	return domain.AccountFacts{
		ID: a.ID, Currency: a.Currency, CanTransfer: a.Kind != AccountLoan && a.Kind != AccountCryptoWallet,
	}
}

// withNext fills in the date of the first Occurrence on or after today.
func withNext(st ScheduledTransaction, now time.Time) ScheduledTransaction {
	if next, ok := st.Schedule.NextFrom(domain.DateOf(now)); ok {
		st.Next = &next.Date
	}

	return st
}

// scheduledPage sorts the Scheduled transactions by name and returns the
// page just after the cursor.
func scheduledPage(list []ScheduledTransaction, after *ScheduledCursor, limit int) ScheduledPage {
	key := func(st ScheduledTransaction) ScheduledCursor {
		return ScheduledCursor{NameKey: nameKey(st.Name), ID: st.ID}
	}

	slices.SortFunc(list, func(a, b ScheduledTransaction) int { return key(a).compare(key(b)) })

	if after != nil {
		list = slices.DeleteFunc(list, func(st ScheduledTransaction) bool { return key(st).compare(*after) <= 0 })
	}

	page := ScheduledPage{Items: list}

	if len(list) > limit {
		page.Items = list[:limit]
		page.Next = new(key(page.Items[limit-1]))
	}

	return page
}

func (c ScheduledCursor) compare(o ScheduledCursor) int {
	return cmp.Or(strings.Compare(c.NameKey, o.NameKey), compareIDs(c.ID, o.ID))
}

// String encodes the cursor for the API.
func (c ScheduledCursor) String() string {
	return BudgetCursor{NameKey: c.NameKey, CategoryID: c.ID}.String()
}

// ParseScheduledCursor decodes a cursor ScheduledCursor.String wrote.
func ParseScheduledCursor(s string) (ScheduledCursor, error) {
	c, err := ParseBudgetCursor(s)
	if err != nil {
		return ScheduledCursor{}, err
	}

	return ScheduledCursor{NameKey: c.NameKey, ID: c.CategoryID}, nil
}
