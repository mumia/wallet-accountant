package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// ErrParentNotFound is returned when a moved Category's new parent isn't
// one of the Household's Categories.
var ErrParentNotFound = errors.New("parent category not found")

// CategoryMoved is a Category the Ledger placed under ParentID (uuid.Nil
// for the root level), at At.
type CategoryMoved struct {
	CategoryID uuid.UUID
	ParentID   uuid.UUID
	At         time.Time
}

// BudgetMerges merges a moved root's Budget into its new root's (budgets
// spec "Merge on move", ADR-0028). Its deferred handler runs it in the
// transaction it was given, set to the event's Household.
type BudgetMerges struct {
	ledger     Ledger
	households Households
	budgets    BudgetAggregate
}

// NewBudgetMerges returns the BudgetMerges service.
func NewBudgetMerges(ledger Ledger, households Households, budgets BudgetAggregate) *BudgetMerges {
	return &BudgetMerges{ledger: ledger, households: households, budgets: budgets}
}

// Moved merges the moved Category's Budget into the Budget of the root of
// the parent it was moved under, as the tree stands now: budget.merged on
// that root and budget.mergedaway on the moved Category, in Category ID
// order. A move to the root level, a Category with no Budget, and a parent
// whose root is now the moved Category itself (it was moved again since)
// merge nothing.
func (m *BudgetMerges) Moved(ctx context.Context, tx *eventstore.Tx, moved CategoryMoved) error {
	if moved.ParentID == uuid.Nil {
		return nil
	}

	fold, _, err := m.budgets.Folds.Load(ctx, tx, BudgetStreamID(moved.CategoryID))
	if err != nil {
		return fmt.Errorf("merge budget of %s: %w", moved.CategoryID, err)
	}

	if fold.State.Plan.Empty() {
		return nil
	}

	root, err := m.rootOf(ctx, tx, moved.ParentID)
	if err != nil {
		return fmt.Errorf("merge budget of %s: %w", moved.CategoryID, err)
	}

	if root == moved.CategoryID {
		return nil
	}

	base, err := m.households.BaseCurrency(ctx, tx)
	if err != nil {
		return fmt.Errorf("merge budget of %s: %w", moved.CategoryID, err)
	}

	merge := func() error {
		_, err := m.budgets.Execute(ctx, tx, BudgetStreamID(root), domain.MergeBudget{
			CategoryID: root, MovedCategoryID: moved.CategoryID, Moved: fold.State.Plan,
			Decimals: base.Decimals(), Through: domain.MonthOf(moved.At).Year(),
		})

		return err //nolint:wrapcheck // wrapped below
	}
	mergeAway := func() error {
		_, err := m.budgets.Execute(ctx, tx, BudgetStreamID(moved.CategoryID),
			domain.MergeBudgetAway{CategoryID: moved.CategoryID})

		return err //nolint:wrapcheck // wrapped below
	}

	steps := []func() error{merge, mergeAway}
	if compareIDs(moved.CategoryID, root) < 0 {
		steps = []func() error{mergeAway, merge}
	}

	for _, step := range steps {
		if err := step(); err != nil {
			return fmt.Errorf("merge budget of %s into %s: %w", moved.CategoryID, root, err)
		}
	}

	return nil
}

// rootOf returns the root of the Category's branch, as the tree stands
// now.
func (m *BudgetMerges) rootOf(ctx context.Context, tx *eventstore.Tx, category uuid.UUID) (uuid.UUID, error) {
	categories, err := m.ledger.Categories(ctx, tx)
	if err != nil {
		return uuid.Nil, err //nolint:wrapcheck // the port's error
	}

	parents := make(map[uuid.UUID]uuid.UUID, len(categories))
	for _, c := range categories {
		parents[c.ID] = c.ParentID
	}

	if _, ok := parents[category]; !ok {
		return uuid.Nil, fmt.Errorf("%w: %s", ErrParentNotFound, category)
	}

	// The Ledger keeps the tree free of cycles; the bound only guards
	// against looping forever if it ever didn't.
	for range len(parents) {
		parent := parents[category]
		if parent == uuid.Nil {
			return category, nil
		}

		category = parent
	}

	return uuid.Nil, fmt.Errorf("%w: %s is in a cycle", ErrParentNotFound, category)
}
