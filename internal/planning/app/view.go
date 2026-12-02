package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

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
// period. Overridden is whether the month's plan is an override, or, in a
// year, whether some month's is.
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

// View is a period's Budgets against its actuals (budgets spec "Views").
// Expense actuals are money out, shown as positive amounts.
type View struct {
	Currency      sharedkernel.Currency
	Income        Side
	Expense       Side
	PlannedNet    sharedkernel.Decimal
	ActualNet     sharedkernel.Decimal
	Uncategorised Flow
	NotConverted  []CurrencyFlow
}

// MonthView is a month's view. Its nets count monthly plans only.
type MonthView struct {
	Month domain.Month
	View
}

// YearView is a year's view: monthly and yearly plans alike, against the
// year's actuals.
type YearView struct {
	Year domain.Year
	View
}

// Month returns the month view, rolled up under the Category tree as it
// stands now.
func (b *Budgets) Month(ctx context.Context, household uuid.UUID, m domain.Month) (MonthView, error) {
	view, err := b.view(ctx, household, m, m, monthSpan(m))
	if err != nil {
		return MonthView{}, fmt.Errorf("budget month %s: %w", m, err)
	}

	return MonthView{Month: m, View: view}, nil
}

// Year returns the year view, rolled up under the Category tree as it
// stands now.
func (b *Budgets) Year(ctx context.Context, household uuid.UUID, y domain.Year) (YearView, error) {
	view, err := b.view(ctx, household, y.January(), domain.NewMonth(int(y), time.December), yearSpan(y))
	if err != nil {
		return YearView{}, fmt.Errorf("budget year %s: %w", y, err)
	}

	return YearView{Year: y, View: view}, nil
}

// view reads the tree, the plans and the actuals of the months from from to
// to, and works out their view.
func (b *Budgets) view(ctx context.Context, household uuid.UUID, from, to domain.Month, s span) (View, error) {
	var out View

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

		sums, err := b.actuals.Sums(ctx, tx, from, to)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		out = s.view(base, categories, budgets, sums)

		return nil
	})
	if err != nil {
		return View{}, err //nolint:wrapcheck // wrapped by the caller
	}

	return out, nil
}

// span is what a view needs to know of its period: a plan's period and
// amount for it, whether that amount includes an override, and whether its
// nets leave yearly roots out.
type span struct {
	period          func(domain.Plan) (domain.Period, bool)
	planned         func(domain.Plan) (sharedkernel.Decimal, bool)
	overridden      func(domain.Plan) bool
	netsMonthlyOnly bool
}

// monthSpan plans monthly Budgets only: a month never plans a yearly one,
// so the nets leave yearly roots out.
func monthSpan(m domain.Month) span {
	return span{
		period:          func(p domain.Plan) (domain.Period, bool) { return p.PeriodIn(m) },
		planned:         func(p domain.Plan) (sharedkernel.Decimal, bool) { return p.PlannedFor(m) },
		overridden:      func(p domain.Plan) bool { return p.Overridden(m) },
		netsMonthlyOnly: true,
	}
}

// yearSpan plans monthly and yearly Budgets alike.
func yearSpan(y domain.Year) span {
	return span{
		period:     func(p domain.Plan) (domain.Period, bool) { return p.PeriodInYear(y) },
		planned:    func(p domain.Plan) (sharedkernel.Decimal, bool) { return p.PlannedForYear(y) },
		overridden: func(p domain.Plan) bool { return p.OverriddenInYear(y) },
	}
}

// monthView works out the month view from the tree, the plans and the
// month's actuals.
func monthView(m domain.Month, base sharedkernel.Currency, categories []Category, budgets []Budget, sums []ActualSum,
) MonthView {
	return MonthView{Month: m, View: monthSpan(m).view(base, categories, budgets, sums)}
}

// yearView works out the year view from the tree, the plans and the year's
// actuals.
func yearView(y domain.Year, base sharedkernel.Currency, categories []Category, budgets []Budget, sums []ActualSum,
) YearView {
	return YearView{Year: y, View: yearSpan(y).view(base, categories, budgets, sums)}
}

// view works out the view from the tree, the plans and the period's
// actuals.
func (s span) view(base sharedkernel.Currency, categories []Category, budgets []Budget, sums []ActualSum) View {
	t := newTree(categories, base, sums)

	plans := make(map[uuid.UUID]domain.Plan, len(budgets))
	for _, b := range budgets {
		plans[b.CategoryID] = b.Plan
	}

	view := View{Currency: base, Uncategorised: t.uncategorised, NotConverted: t.notConverted}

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
		period, budgeted := s.period(plan)

		if !budgeted && !t.active(root.ID) {
			continue
		}

		r := Root{Node: t.node(root, root.Kind), Period: period, Overridden: s.overridden(plan)}

		if planned, ok := s.planned(plan); ok {
			r.Planned, r.Remaining = &planned, new(planned.Sub(r.Actual))
			side.PlannedTotal = side.PlannedTotal.Add(planned)
		}

		side.ActualTotal = side.ActualTotal.Add(r.Actual)
		side.Categories = append(side.Categories, r)

		if !s.netsMonthlyOnly || period != domain.Yearly {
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
