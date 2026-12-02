package app

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// Stream type and event types of the Budget aggregate (ADR-0015).
const (
	Source = "/planning"

	BudgetStreamType          = "planning.budget"
	BudgetChangedType         = "io.walletaccountant.planning.budget.changed.v1"
	BudgetOverrideSetType     = "io.walletaccountant.planning.budget.overrideset.v1"
	BudgetOverrideClearedType = "io.walletaccountant.planning.budget.overridecleared.v1"
	BudgetMergedType          = "io.walletaccountant.planning.budget.merged.v1"
	BudgetMergedAwayType      = "io.walletaccountant.planning.budget.mergedaway.v1"
)

var (
	// ErrHouseholdNotFound is returned for a Household the caller may not
	// know exists (Households' request transaction decides it).
	ErrHouseholdNotFound = householdsapp.ErrHouseholdNotFound
	// ErrCategoryNotFound is returned for a Category that isn't the
	// Household's.
	ErrCategoryNotFound = errors.New("category not found")
	// ErrInternalCategory is returned for a Budget on an Internal Category.
	ErrInternalCategory = errors.New("internal categories have no budget")
	// ErrInvalidCursor is returned for a cursor this API didn't hand out.
	ErrInvalidCursor = errors.New("invalid cursor")
)

// HouseholdScope is the Households port every Household-scoped request runs
// through: one transaction, the caller's User resolved and its membership
// checked, app.household_id set (ADR-0014).
type HouseholdScope interface {
	InHousehold(ctx context.Context, household uuid.UUID,
		fn func(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) error) error
}

// Households is the Households port Planning reads the Base currency
// through.
type Households interface {
	// BaseCurrency returns the Base currency of the Household the
	// transaction is set to.
	BaseCurrency(ctx context.Context, tx *eventstore.Tx) (sharedkernel.Currency, error)
}

// CategoryKind is what a Category is for, as Planning needs it (ADR-0004).
type CategoryKind string

// The Category kinds.
const (
	CategoryIncome   CategoryKind = "INCOME"
	CategoryExpense  CategoryKind = "EXPENSE"
	CategoryInternal CategoryKind = "INTERNAL"
)

// InternalRole names an Internal Category, as Planning needs it: only
// Uncategorised matters to it.
type InternalRole string

// RoleUncategorised is the Uncategorised Category's role.
const RoleUncategorised InternalRole = "UNCATEGORISED"

// Category is one node of the Household's Category tree. ParentID is
// uuid.Nil for a root; InternalRole is empty except for Uncategorised.
type Category struct {
	ID           uuid.UUID
	ParentID     uuid.UUID
	Name         string
	Kind         CategoryKind
	InternalRole InternalRole
}

// Ledger is the Ledger port Planning reads the Category tree through.
type Ledger interface {
	// Categories returns every Category of the Household the transaction
	// is set to, Internal Categories included, as the tree stands now.
	Categories(ctx context.Context, tx *eventstore.Tx) ([]Category, error)
}

// budgetStreams is the namespace of the Budget streams' IDs.
var budgetStreams = uuid.MustParse("019adb7e-5c1e-7d2a-9b3f-6a1e2c4d8b01")

// BudgetStreamID is the ID of the Category's Budget stream: a name-based
// UUID (v5) of the Category's ID, since a stream can't share its ID with
// the Category's own stream.
func BudgetStreamID(category uuid.UUID) uuid.UUID { return uuid.NewSHA1(budgetStreams, category[:]) }

// BudgetAggregate is the Budget Decider wired to the runtime.
type BudgetAggregate = eventstore.Aggregate[domain.BudgetState, domain.BudgetCommand, domain.BudgetEvent]

// NewBudgetAggregate wires the Budget Decider to its fold store.
func NewBudgetAggregate(folds eventstore.FoldStore[domain.BudgetState]) BudgetAggregate {
	codec := eventstore.NewCodec[domain.BudgetEvent](Source)
	eventstore.Register[domain.BudgetEvent, domain.BudgetChanged](codec, BudgetChangedType)
	eventstore.Register[domain.BudgetEvent, domain.BudgetOverrideSet](codec, BudgetOverrideSetType)
	eventstore.Register[domain.BudgetEvent, domain.BudgetOverrideCleared](codec, BudgetOverrideClearedType)
	eventstore.Register[domain.BudgetEvent, domain.BudgetMerged](codec, BudgetMergedType)
	eventstore.Register[domain.BudgetEvent, domain.BudgetMergedAway](codec, BudgetMergedAwayType)

	return BudgetAggregate{
		StreamType:        BudgetStreamType,
		Decider:           domain.Budget,
		Codec:             codec,
		Folds:             folds,
		FoldSchemaVersion: 1,
	}
}

// Budget is a root Category's plan, as the API sees it. Currency is the
// Household's Base currency, which its amounts are in.
type Budget struct {
	CategoryID uuid.UUID
	Plan       domain.Plan
	Currency   sharedkernel.Currency
}

// BudgetReader reads the Household's Budget folds.
type BudgetReader interface {
	// Budgets returns every Budget of the Household whose plan isn't
	// empty, in any order.
	Budgets(ctx context.Context, tx *eventstore.Tx) ([]Budget, error)
}

// BudgetCursor is where a page of Budgets starts: just after this one, in
// the order of their Categories' names (lower case), then IDs.
type BudgetCursor struct {
	NameKey    string
	CategoryID uuid.UUID
}

// BudgetPage is a page of Budgets; Next is nil on the last page.
type BudgetPage struct {
	Items []Budget
	Next  *BudgetCursor
}

// BudgetChange is the request to change a Budget from a month on; a nil
// Amount ends it from that month.
type BudgetChange struct {
	From   domain.Month
	Period domain.Period
	Amount *domain.Money
}

// BudgetChanged is a Budget as a change left it, and the overrides the
// change dropped, by month.
type BudgetChanged struct {
	Budget
	Dropped []domain.Override
}

// Budgets manages a Household's Budgets and shows them against their
// actuals (budgets spec).
type Budgets struct {
	scope      HouseholdScope
	ledger     Ledger
	households Households
	budgets    BudgetAggregate
	reader     BudgetReader
	actuals    ActualReader
}

// NewBudgets returns the Budgets service.
func NewBudgets(scope HouseholdScope, ledger Ledger, households Households, budgets BudgetAggregate,
	reader BudgetReader, actuals ActualReader,
) *Budgets {
	return &Budgets{
		scope: scope, ledger: ledger, households: households, budgets: budgets, reader: reader, actuals: actuals,
	}
}

// Change sets the Budget of the Category from a month on, or ends it
// (consistency map: Change Budget). The Category must be one of the
// Household's, not Internal, and a root; the amount at least zero, in the
// Base currency, with no more than its decimal places. The same change
// again records nothing. The overrides the change leaves in months the
// Category isn't monthly are dropped, and returned.
func (b *Budgets) Change(ctx context.Context, household, category uuid.UUID, req BudgetChange) (BudgetChanged, error) {
	var out BudgetChanged

	err := b.command(ctx, household, category, func(root bool, base sharedkernel.Currency) domain.BudgetCommand {
		return domain.ChangeBudget{
			CategoryID: category, From: req.From, Period: req.Period, Amount: req.Amount, Root: root, BaseCurrency: base,
		}
	}, func(res budgetResult, base sharedkernel.Currency) {
		out.Budget = Budget{CategoryID: category, Plan: res.State.Plan, Currency: base}

		for _, e := range res.Events {
			if ev, ok := e.Event.(domain.BudgetChanged); ok {
				out.Dropped = append(out.Dropped, ev.Dropped...)
			}
		}
	})
	if err != nil {
		return BudgetChanged{}, fmt.Errorf("change budget %s: %w", category, err)
	}

	return out, nil
}

// SetOverride sets the monthly Budget's amount for one month (consistency
// map: Set Budget override). The Category is checked as Change checks it,
// the amount too, and the Category must be monthly that month. The same
// override again records nothing.
func (b *Budgets) SetOverride(ctx context.Context, household, category uuid.UUID, m domain.Month, amount domain.Money,
) (Budget, error) {
	var out Budget

	err := b.command(ctx, household, category, func(root bool, base sharedkernel.Currency) domain.BudgetCommand {
		return domain.SetBudgetOverride{CategoryID: category, Month: m, Amount: amount, Root: root, BaseCurrency: base}
	}, func(res budgetResult, base sharedkernel.Currency) {
		out = Budget{CategoryID: category, Plan: res.State.Plan, Currency: base}
	})
	if err != nil {
		return Budget{}, fmt.Errorf("set budget override %s %s: %w", category, m, err)
	}

	return out, nil
}

// ClearOverride clears the month's override (consistency map: Clear Budget
// override); a month with none, an Internal Category's or a
// sub-Category's among them, records nothing. The Category must be one of
// the Household's.
func (b *Budgets) ClearOverride(ctx context.Context, household, category uuid.UUID, m domain.Month) error {
	err := b.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		if _, err := b.category(ctx, tx, category); err != nil {
			return err
		}

		_, err := b.budgets.Execute(ctx, tx, BudgetStreamID(category),
			domain.ClearBudgetOverride{CategoryID: category, Month: m})

		return err //nolint:wrapcheck // the Decider's refusal or the runtime's error
	})
	if err != nil {
		return fmt.Errorf("clear budget override %s %s: %w", category, m, err)
	}

	return nil
}

type budgetResult = eventstore.Result[domain.BudgetState, domain.BudgetEvent]

// command runs a command that sets a plan on the Category's Budget: the
// Category must be one of the Household's and not Internal; whether it is
// a root, and the Base currency, go into the command.
func (b *Budgets) command(ctx context.Context, household, category uuid.UUID,
	cmd func(root bool, base sharedkernel.Currency) domain.BudgetCommand,
	done func(res budgetResult, base sharedkernel.Currency),
) error {
	return b.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error { //nolint:wrapcheck // wrapped by the caller
		c, err := b.category(ctx, tx, category)
		if err != nil {
			return err
		}

		if c.Kind == CategoryInternal {
			return ErrInternalCategory
		}

		base, err := b.households.BaseCurrency(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the port's error
		}

		res, err := b.budgets.Execute(ctx, tx, BudgetStreamID(category), cmd(c.ParentID == uuid.Nil, base))
		if err != nil {
			return err //nolint:wrapcheck // the Decider's refusal or the runtime's error
		}

		done(res, base)

		return nil
	})
}

// category returns the Household's Category; ErrCategoryNotFound when it
// isn't the Household's.
func (b *Budgets) category(ctx context.Context, tx *eventstore.Tx, category uuid.UUID) (Category, error) {
	categories, err := b.ledger.Categories(ctx, tx)
	if err != nil {
		return Category{}, err //nolint:wrapcheck // the port's error
	}

	i := slices.IndexFunc(categories, func(c Category) bool { return c.ID == category })
	if i < 0 {
		return Category{}, ErrCategoryNotFound
	}

	return categories[i], nil
}

// Get returns the Category's Budget: an empty plan when it has none. A
// Category that isn't the Household's is ErrCategoryNotFound.
func (b *Budgets) Get(ctx context.Context, household, category uuid.UUID) (Budget, error) {
	var out Budget

	err := b.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		if _, err := b.category(ctx, tx, category); err != nil {
			return err
		}

		base, err := b.households.BaseCurrency(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the port's error
		}

		fold, _, err := b.budgets.Folds.Load(ctx, tx, BudgetStreamID(category))
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		out = Budget{CategoryID: category, Plan: fold.State.Plan, Currency: base}

		return nil
	})
	if err != nil {
		return Budget{}, fmt.Errorf("get budget %s: %w", category, err)
	}

	return out, nil
}

// List returns a page of the Household's Budgets whose plan isn't empty,
// by their Categories' names.
func (b *Budgets) List(ctx context.Context, household uuid.UUID, after *BudgetCursor, limit int) (BudgetPage, error) {
	var page BudgetPage

	err := b.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		budgets, err := b.reader.Budgets(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		categories, err := b.ledger.Categories(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the port's error
		}

		base, err := b.households.BaseCurrency(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the port's error
		}

		for i := range budgets {
			budgets[i].Currency = base
		}

		page = budgetPage(budgets, categories, after, limit)

		return nil
	})
	if err != nil {
		return BudgetPage{}, fmt.Errorf("list budgets: %w", err)
	}

	return page, nil
}

// budgetPage sorts the Budgets by their Categories' names and returns the
// page just after the cursor.
func budgetPage(budgets []Budget, categories []Category, after *BudgetCursor, limit int) BudgetPage {
	names := make(map[uuid.UUID]string, len(categories))
	for _, c := range categories {
		names[c.ID] = nameKey(c.Name)
	}

	key := func(b Budget) BudgetCursor {
		return BudgetCursor{NameKey: names[b.CategoryID], CategoryID: b.CategoryID}
	}

	slices.SortFunc(budgets, func(a, b Budget) int { return key(a).compare(key(b)) })

	if after != nil {
		budgets = slices.DeleteFunc(budgets, func(b Budget) bool { return key(b).compare(*after) <= 0 })
	}

	page := BudgetPage{Items: budgets}

	if len(budgets) > limit {
		page.Items = budgets[:limit]
		page.Next = new(key(page.Items[limit-1]))
	}

	return page
}

func nameKey(name string) string { return strings.ToLower(name) }

func (c BudgetCursor) compare(o BudgetCursor) int {
	return cmp.Or(strings.Compare(c.NameKey, o.NameKey), compareIDs(c.CategoryID, o.CategoryID))
}

func compareIDs(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }

// String encodes the cursor for the API.
func (c BudgetCursor) String() string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.CategoryID.String() + "|" + c.NameKey))
}

// ParseBudgetCursor decodes a cursor BudgetCursor.String wrote.
func ParseBudgetCursor(s string) (BudgetCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return BudgetCursor{}, ErrInvalidCursor
	}

	id, name, ok := strings.Cut(string(raw), "|")
	if !ok {
		return BudgetCursor{}, ErrInvalidCursor
	}

	u, err := uuid.Parse(id)
	if err != nil {
		return BudgetCursor{}, ErrInvalidCursor
	}

	return BudgetCursor{NameKey: name, CategoryID: u}, nil
}
