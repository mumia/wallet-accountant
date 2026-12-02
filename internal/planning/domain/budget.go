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
)

var (
	// ErrInvalidBudget is returned, as an *InvalidBudgetError, for a Budget
	// command that is refused.
	ErrInvalidBudget = errors.New("invalid budget")
	// ErrUnknownPeriod is returned for a period that is neither MONTHLY nor
	// YEARLY.
	ErrUnknownPeriod = errors.New("unknown budget period")
	// ErrMonthRequired is returned for a change without its month.
	ErrMonthRequired = errors.New("budget change month required")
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
	// BudgetEvent is a Budget's event.
	BudgetEvent interface{ isBudgetEvent() }

	// BudgetChanged is recorded when a change replaces the plan of the
	// Category from its month until the next later change. Amount, in the
	// Base currency, is nil when the change ends the Budget.
	BudgetChanged struct {
		CategoryID sharedkernel.ID       `json:"categoryid"`
		From       Month                 `json:"from"`
		Period     Period                `json:"period"`
		Amount     *sharedkernel.Decimal `json:"amount,omitempty"`
	}
)

func (BudgetChanged) isBudgetEvent() {}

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
	default:
		return nil, nil
	}
}

// changeBudget checks the change (budgets spec "Validation") and records
// it, unless it is the same change again. A year never mixes the two
// periods, so a change that would leave one doing so is refused.
func changeBudget(s BudgetState, c ChangeBudget) ([]BudgetEvent, error) {
	switch {
	case c.CategoryID == sharedkernel.NilID:
		return nil, ErrCategoryRequired
	case s.CategoryID != sharedkernel.NilID && s.CategoryID != c.CategoryID:
		return nil, ErrOtherCategory
	case c.From.IsZero():
		return nil, ErrMonthRequired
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
	}}, nil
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
	if ev, ok := e.Event.(BudgetChanged); ok {
		s.CategoryID = ev.CategoryID
		s.Plan, _ = s.Plan.With(Change{From: ev.From, Period: ev.Period, Amount: ev.Amount})
	}

	return s
}
