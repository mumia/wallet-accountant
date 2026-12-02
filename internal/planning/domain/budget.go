package domain

import (
	"errors"
	"fmt"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider"
)

// BudgetRefusal is why a Budget command is refused: the contract's names.
type BudgetRefusal string

// The reasons a Budget command is refused.
const (
	// BudgetNotARootCategory: the Category has a parent; only root
	// Categories have Budgets (ADR-0028).
	BudgetNotARootCategory BudgetRefusal = "NOT_A_ROOT_CATEGORY"
	// BudgetNegativeAmount: an amount below zero.
	BudgetNegativeAmount BudgetRefusal = "NEGATIVE_AMOUNT"
	// BudgetInvalidAmount: an amount in another currency than the
	// Household's Base currency, or with more than its decimal places.
	BudgetInvalidAmount BudgetRefusal = "INVALID_AMOUNT"
	// BudgetNotFromJanuary: a YEARLY change, or one switching period, that
	// doesn't start in a January; or one that would leave a later change
	// switching period outside a January.
	BudgetNotFromJanuary BudgetRefusal = "NOT_FROM_JANUARY"
	// BudgetNotMonthly: an override for a month the Category isn't
	// monthly.
	BudgetNotMonthly BudgetRefusal = "NOT_MONTHLY"
)

var (
	// ErrInvalidBudget is returned, as an *InvalidBudgetError, for a Budget
	// command that is refused.
	ErrInvalidBudget = errors.New("invalid budget")
	// ErrUnknownPeriod is returned for a period that is neither MONTHLY nor
	// YEARLY.
	ErrUnknownPeriod = errors.New("unknown budget period")
	// ErrMonthRequired is returned for a change without its month.
	ErrMonthRequired = errors.New("budget month required")
	// ErrCategoryRequired is returned for a change without its Category.
	ErrCategoryRequired = errors.New("budget category required")
	// ErrOtherCategory is returned for a change naming another Category
	// than the Budget's.
	ErrOtherCategory = errors.New("budget belongs to another category")
)

// InvalidBudgetError is a Budget command refused, and why.
type InvalidBudgetError struct {
	Reason BudgetRefusal
}

func (e *InvalidBudgetError) Error() string {
	return fmt.Sprintf("%s: %s", ErrInvalidBudget, e.Reason)
}

func (e *InvalidBudgetError) Unwrap() error { return ErrInvalidBudget }

func refusedBudget(reason BudgetRefusal) error { return &InvalidBudgetError{Reason: reason} }

// Money is an amount in a currency, as a command gives it.
type Money struct {
	Amount   sharedkernel.Decimal
	Currency string
}

// BudgetState is a Budget's fold: its Category and that Category's plan.
// CategoryID is the zero ID until the first change.
type BudgetState struct {
	CategoryID sharedkernel.ID
	Plan       Plan
}

type (
	// BudgetCommand is a command to a Budget.
	BudgetCommand interface{ isBudgetCommand() }

	// ChangeBudget sets the Budget's recurring amount from a month on, or
	// ends it from that month when Amount is nil. Root says whether the
	// Category is a root, and BaseCurrency is the Household's: the
	// application service looks both up.
	ChangeBudget struct {
		CategoryID   sharedkernel.ID
		From         Month
		Period       Period
		Amount       *Money
		Root         bool
		BaseCurrency sharedkernel.Currency
	}
)

func (ChangeBudget) isBudgetCommand() {}

type (
	// SetBudgetOverride sets the monthly Budget's amount for one month.
	// Root and BaseCurrency are as ChangeBudget's.
	SetBudgetOverride struct {
		CategoryID   sharedkernel.ID
		Month        Month
		Amount       Money
		Root         bool
		BaseCurrency sharedkernel.Currency
	}

	// ClearBudgetOverride clears the month's override, if there is one.
	ClearBudgetOverride struct {
		CategoryID sharedkernel.ID
		Month      Month
	}
)

func (SetBudgetOverride) isBudgetCommand()   {}
func (ClearBudgetOverride) isBudgetCommand() {}

type (
	// MergeBudget merges the plan of a Category moved under the root,
	// Moved, into the root's Budget (ADR-0028). Decimals are the Base
	// currency's decimal places and Through the year of the move, as Merge
	// takes them.
	MergeBudget struct {
		CategoryID      sharedkernel.ID
		MovedCategoryID sharedkernel.ID
		Moved           Plan
		Decimals        int
		Through         Year
	}

	// MergeBudgetAway empties the Budget of a Category merged into its new
	// root's.
	MergeBudgetAway struct {
		CategoryID sharedkernel.ID
	}
)

func (MergeBudget) isBudgetCommand()     {}
func (MergeBudgetAway) isBudgetCommand() {}

type (
	// BudgetEvent is a Budget's event.
	BudgetEvent interface{ isBudgetEvent() }

	// BudgetChanged is recorded when a change replaces the plan of the
	// Category from its month until the next later change. Amount, in the
	// Base currency, is nil when the change ends the Budget. Dropped are the
	// overrides the change left in months the Category isn't monthly, by
	// month.
	BudgetChanged struct {
		CategoryID sharedkernel.ID       `json:"categoryid"`
		From       Month                 `json:"from"`
		Period     Period                `json:"period"`
		Amount     *sharedkernel.Decimal `json:"amount,omitempty"`
		Dropped    []Override            `json:"droppedoverrides,omitempty"`
	}

	// BudgetOverrideSet is recorded when a month's override is set, in the
	// Base currency.
	BudgetOverrideSet struct {
		CategoryID sharedkernel.ID      `json:"categoryid"`
		Month      Month                `json:"month"`
		Amount     sharedkernel.Decimal `json:"amount"`
	}

	// BudgetOverrideCleared is recorded when a month's override is cleared.
	BudgetOverrideCleared struct {
		CategoryID sharedkernel.ID `json:"categoryid"`
		Month      Month           `json:"month"`
	}

	// BudgetMerged is recorded on a root's Budget when the Budget of a
	// Category moved under it merges into it: Plan is the root's plan
	// afterwards.
	BudgetMerged struct {
		CategoryID      sharedkernel.ID `json:"categoryid"`
		MovedCategoryID sharedkernel.ID `json:"movedcategoryid"`
		Plan            Plan            `json:"plan"`
	}

	// BudgetMergedAway is recorded on a moved Category's Budget when it
	// merges into its new root's, leaving it with an empty plan.
	BudgetMergedAway struct {
		CategoryID sharedkernel.ID `json:"categoryid"`
	}
)

func (BudgetChanged) isBudgetEvent()         {}
func (BudgetOverrideSet) isBudgetEvent()     {}
func (BudgetOverrideCleared) isBudgetEvent() {}
func (BudgetMerged) isBudgetEvent()          {}
func (BudgetMergedAway) isBudgetEvent()      {}

// Budget is the Budget Decider: one per root Category, its stream's ID
// derived from the Category's (the application's BudgetStreamID).
var Budget = decider.Decider[BudgetState, BudgetCommand, BudgetEvent]{
	Decide: decideBudget,
	Evolve: evolveBudget,
}

func decideBudget(s BudgetState, c BudgetCommand) ([]BudgetEvent, error) {
	switch c := c.(type) {
	case ChangeBudget:
		return changeBudget(s, c)
	case SetBudgetOverride:
		return setOverride(s, c)
	case ClearBudgetOverride:
		return clearOverride(s, c)
	case MergeBudget:
		return mergeBudget(s, c)
	case MergeBudgetAway:
		return mergeAway(s, c)
	default:
		return nil, nil
	}
}

// changeBudget checks the change (budgets spec "Validation") and records
// it, unless it is the same change again. A year never mixes the two
// periods, so a change that would leave one doing so is refused. The
// overrides it leaves in months the Category isn't monthly are dropped: a
// switch to yearly from a January, or an end, drops those from its month
// until the next later change.
func changeBudget(s BudgetState, c ChangeBudget) ([]BudgetEvent, error) {
	if err := checkTarget(s, c.CategoryID, c.From); err != nil {
		return nil, err
	}

	switch {
	case !c.Root:
		return nil, refusedBudget(BudgetNotARootCategory)
	case c.Period != Monthly && c.Period != Yearly:
		return nil, fmt.Errorf("%w: %q", ErrUnknownPeriod, c.Period)
	}

	change := Change{From: c.From, Period: c.Period}

	if c.Amount != nil {
		amount, err := budgetAmount(*c.Amount, c.BaseCurrency)
		if err != nil {
			return nil, err
		}

		change.Amount = &amount
	}

	plan, changed := s.Plan.With(change)
	if !changed {
		return nil, nil
	}

	if plan.switchesOutsideJanuary() {
		return nil, refusedBudget(BudgetNotFromJanuary)
	}

	return []BudgetEvent{BudgetChanged{
		CategoryID: c.CategoryID, From: change.From, Period: change.Period, Amount: change.Amount,
		Dropped: plan.UnplannedOverrides(),
	}}, nil
}

// checkTarget checks a command names the Budget's Category and a month.
func checkTarget(s BudgetState, category sharedkernel.ID, m Month) error {
	if err := checkCategory(s, category); err != nil {
		return err
	}

	if m.IsZero() {
		return ErrMonthRequired
	}

	return nil
}

// checkCategory checks a command names the Budget's Category.
func checkCategory(s BudgetState, category sharedkernel.ID) error {
	switch {
	case category == sharedkernel.NilID:
		return ErrCategoryRequired
	case s.CategoryID != sharedkernel.NilID && s.CategoryID != category:
		return ErrOtherCategory
	default:
		return nil
	}
}

// setOverride checks the override (budgets spec "Validation") and records
// it, unless it is the same override again. 0 is an override like any
// other.
func setOverride(s BudgetState, c SetBudgetOverride) ([]BudgetEvent, error) {
	if err := checkTarget(s, c.CategoryID, c.Month); err != nil {
		return nil, err
	}

	if !c.Root {
		return nil, refusedBudget(BudgetNotARootCategory)
	}

	amount, err := budgetAmount(c.Amount, c.BaseCurrency)
	if err != nil {
		return nil, err
	}

	if period, ok := s.Plan.PeriodIn(c.Month); !ok || period != Monthly {
		return nil, refusedBudget(BudgetNotMonthly)
	}

	if _, changed := s.Plan.WithOverride(Override{Month: c.Month, Amount: amount}); !changed {
		return nil, nil
	}

	return []BudgetEvent{BudgetOverrideSet{CategoryID: c.CategoryID, Month: c.Month, Amount: amount}}, nil
}

// clearOverride records the month's override cleared; nothing when it has
// none.
func clearOverride(s BudgetState, c ClearBudgetOverride) ([]BudgetEvent, error) {
	if err := checkTarget(s, c.CategoryID, c.Month); err != nil {
		return nil, err
	}

	if _, changed := s.Plan.WithoutOverride(c.Month); !changed {
		return nil, nil
	}

	return []BudgetEvent{BudgetOverrideCleared(c)}, nil
}

// mergeBudget records the moved plan merged into the root's; nothing when
// it is empty.
func mergeBudget(s BudgetState, c MergeBudget) ([]BudgetEvent, error) {
	if err := checkCategory(s, c.CategoryID); err != nil {
		return nil, err
	}

	if c.Moved.Empty() {
		return nil, nil
	}

	return []BudgetEvent{BudgetMerged{
		CategoryID: c.CategoryID, MovedCategoryID: c.MovedCategoryID,
		Plan: Merge(s.Plan, c.Moved, c.Decimals, c.Through),
	}}, nil
}

// mergeAway records the Budget merged away; nothing when its plan is
// already empty.
func mergeAway(s BudgetState, c MergeBudgetAway) ([]BudgetEvent, error) {
	if err := checkCategory(s, c.CategoryID); err != nil {
		return nil, err
	}

	if s.Plan.Empty() {
		return nil, nil
	}

	return []BudgetEvent{BudgetMergedAway(c)}, nil
}

// budgetAmount checks an amount is at least zero, in the Base currency and
// within its decimal places.
func budgetAmount(m Money, base sharedkernel.Currency) (sharedkernel.Decimal, error) {
	switch {
	case m.Amount.IsNegative():
		return sharedkernel.Decimal{}, refusedBudget(BudgetNegativeAmount)
	case m.Currency != base.Code(),
		!m.Amount.Equal(m.Amount.Round(int32(base.Decimals()))): //nolint:gosec // at most 18 places
		return sharedkernel.Decimal{}, refusedBudget(BudgetInvalidAmount)
	default:
		return m.Amount, nil
	}
}

func evolveBudget(s BudgetState, e decider.Envelope[BudgetEvent]) BudgetState {
	switch ev := e.Event.(type) {
	case BudgetChanged:
		s.CategoryID = ev.CategoryID
		s.Plan, _ = s.Plan.With(Change{From: ev.From, Period: ev.Period, Amount: ev.Amount})
		s.Plan = s.Plan.WithoutOverrides(ev.Dropped)
	case BudgetOverrideSet:
		s.CategoryID = ev.CategoryID
		s.Plan, _ = s.Plan.WithOverride(Override{Month: ev.Month, Amount: ev.Amount})
	case BudgetOverrideCleared:
		s.Plan, _ = s.Plan.WithoutOverride(ev.Month)
	case BudgetMerged:
		s.CategoryID = ev.CategoryID
		s.Plan = ev.Plan
	case BudgetMergedAway:
		s.CategoryID = ev.CategoryID
		// An empty list, not none: the read model counts its changes.
		s.Plan = Plan{Changes: []Change{}}
	}

	return s
}
