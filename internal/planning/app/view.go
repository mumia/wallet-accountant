package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// Flow is money in and money out over a period, both as positive amounts.
type Flow struct {
	MoneyIn  sharedkernel.Decimal
	MoneyOut sharedkernel.Decimal
}

// CurrencyFlow is the Flow left out of a view because it was in another
// currency than the Base currency.
type CurrencyFlow struct {
	Currency string
	Flow
}

// Node is a sub-Category under a root in a view, with its actual: its whole
// sub-tree's, rolled up.
type Node struct {
	CategoryID uuid.UUID
	Name       string
	Actual     sharedkernel.Decimal
	Children   []Node
}

// Root is a root Category in a view: its Budget for the period, if it has
// one, and the actual of its whole sub-tree. Period is empty without a
// Budget; Planned and Remaining are nil when nothing is planned for the
// period.
type Root struct {
	Node

	Period     domain.Period
	Planned    *sharedkernel.Decimal
	Overridden bool
	Remaining  *sharedkernel.Decimal
}

// Side is the Income or the Expense half of a view: its roots by name and
// their totals.
type Side struct {
	PlannedTotal sharedkernel.Decimal
	ActualTotal  sharedkernel.Decimal
	Categories   []Root
}

// MonthView is a month's Budgets against its actuals (budgets spec
// "Views"). Expense actuals are money out, shown as positive amounts.
type MonthView struct {
	Month         domain.Month
	Currency      sharedkernel.Currency
	Income        Side
	Expense       Side
	PlannedNet    sharedkernel.Decimal
	ActualNet     sharedkernel.Decimal
	Uncategorised Flow
	NotConverted  []CurrencyFlow
}

// Month returns the month view, rolled up under the Category tree as it
// stands now.
func (b *Budgets) Month(ctx context.Context, household uuid.UUID, m domain.Month) (MonthView, error) {
	var out MonthView

	err := b.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		categories, err := b.ledger.Categories(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the port's error
		}

		base, err := b.households.BaseCurrency(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the port's error
		}

		budgets, err := b.reader.Budgets(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		sums, err := b.actuals.Sums(ctx, tx, m, m)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		out = monthView(m, base, categories, budgets, sums)

		return nil
	})
	if err != nil {
		return MonthView{}, fmt.Errorf("budget month %s: %w", m, err)
	}

	return out, nil
}

// monthView works out the month view from the tree, the plans and the
// month's actuals.
func monthView(m domain.Month, base sharedkernel.Currency, categories []Category, budgets []Budget, sums []ActualSum,
) MonthView {
	t := newTree(categories, base, sums)

	plans := make(map[uuid.UUID]domain.Plan, len(budgets))
	for _, b := range budgets {
		plans[b.CategoryID] = b.Plan
	}

	view := MonthView{Month: m, Currency: base, Uncategorised: t.uncategorised, NotConverted: t.notConverted}

	for _, root := range t.children[uuid.Nil] {
		var side *Side

		switch root.Kind {
		case CategoryIncome:
			side = &view.Income
		case CategoryExpense:
			side = &view.Expense
		default:
			continue
		}

		plan := plans[root.ID]
		period, budgeted := plan.PeriodIn(m)

		if !budgeted && !t.active(root.ID) {
			continue
		}

		r := Root{Node: t.node(root, root.Kind), Period: period}

		if planned, ok := plan.PlannedFor(m); ok {
			r.Planned, r.Remaining = &planned, new(planned.Sub(r.Actual))
			side.PlannedTotal = side.PlannedTotal.Add(planned)
		}

		side.ActualTotal = side.ActualTotal.Add(r.Actual)
		side.Categories = append(side.Categories, r)

		// The nets leave yearly roots out: a month never plans them.
		if period != domain.Yearly {
			view.ActualNet = view.ActualNet.Add(signed(root.Kind, r.Actual))
		}
	}

	view.PlannedNet = view.Income.PlannedTotal.Sub(view.Expense.PlannedTotal)

	return view
}

// signed turns an actual back into money in (positive) or out (negative).
func signed(kind CategoryKind, actual sharedkernel.Decimal) sharedkernel.Decimal {
	if kind == CategoryExpense {
		return actual.Neg()
	}

	return actual
}

// tree is the Category tree with a period's actuals in the Base currency,
// rolled up when asked.
type tree struct {
	children map[uuid.UUID][]Category
	net      map[uuid.UUID]sharedkernel.Decimal
	activity map[uuid.UUID]bool

	uncategorised Flow
	notConverted  []CurrencyFlow
}

func newTree(categories []Category, base sharedkernel.Currency, sums []ActualSum) *tree {
	t := &tree{
		children: map[uuid.UUID][]Category{},
		net:      map[uuid.UUID]sharedkernel.Decimal{},
		activity: map[uuid.UUID]bool{},
	}

	known := make(map[uuid.UUID]Category, len(categories))
	for _, c := range categories {
		known[c.ID] = c
		t.children[c.ParentID] = append(t.children[c.ParentID], c)
	}

	for _, cs := range t.children {
		slices.SortFunc(cs, func(a, b Category) int {
			return cmp.Or(strings.Compare(nameKey(a.Name), nameKey(b.Name)), compareIDs(a.ID, b.ID))
		})
	}

	foreign := map[string]Flow{}

	for _, s := range sums {
		c, ok := known[s.CategoryID]
		if !ok {
			continue
		}

		counted := c.Kind == CategoryIncome || c.Kind == CategoryExpense
		uncategorised := c.InternalRole == RoleUncategorised

		switch {
		case !counted && !uncategorised:
			// Transfer legs and Opening balances never count.
		case s.Currency != base.Code():
			f := foreign[s.Currency]
			f.MoneyIn, f.MoneyOut = f.MoneyIn.Add(s.MoneyIn), f.MoneyOut.Sub(s.MoneyOut)
			foreign[s.Currency] = f
		case uncategorised:
			t.uncategorised.MoneyIn = t.uncategorised.MoneyIn.Add(s.MoneyIn)
			t.uncategorised.MoneyOut = t.uncategorised.MoneyOut.Sub(s.MoneyOut)
		default:
			t.net[c.ID] = t.net[c.ID].Add(s.Net)
			t.activity[c.ID] = t.activity[c.ID] || s.Active
		}
	}

	for currency, f := range foreign {
		if !f.MoneyIn.IsZero() || !f.MoneyOut.IsZero() {
			t.notConverted = append(t.notConverted, CurrencyFlow{Currency: currency, Flow: f})
		}
	}

	slices.SortFunc(t.notConverted, func(a, b CurrencyFlow) int { return strings.Compare(a.Currency, b.Currency) })

	return t
}

// active reports whether the Category or anything under it had activity.
func (t *tree) active(id uuid.UUID) bool {
	if t.activity[id] {
		return true
	}

	return slices.ContainsFunc(t.children[id], func(c Category) bool { return t.active(c.ID) })
}

// node is the Category with its rolled-up actual, in its root's kind, and
// its sub-Categories that had activity.
func (t *tree) node(c Category, kind CategoryKind) Node {
	n := Node{CategoryID: c.ID, Name: c.Name, Actual: signed(kind, t.net[c.ID]), Children: []Node{}}

	for _, child := range t.children[c.ID] {
		if !t.active(child.ID) {
			continue
		}

		sub := t.node(child, kind)
		n.Actual = n.Actual.Add(sub.Actual)
		n.Children = append(n.Children, sub)
	}

	return n
}
