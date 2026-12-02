// Package http is the Planning HTTP adapter: the Budget operations of the
// ogen server.
package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/mumia/wallet-accountant/internal/planning/app"
	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/amount"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// Problem types for a Budget command that is refused.
const (
	// InvalidBudgetType is for a Budget command the domain refuses; its
	// reason says why.
	InvalidBudgetType = "/problems/invalid-budget"
	// InvalidCategoryType is for a Category that isn't the Household's.
	InvalidCategoryType = "/problems/invalid-category"
	// InternalCategoryType is for an Internal Category.
	InternalCategoryType = "/problems/internal-category"
	// InvalidCursorType is for a cursor this API didn't hand out.
	InvalidCursorType = "/problems/invalid-cursor"
)

// DefaultPageSize is how many items a page holds when the request doesn't
// say.
const DefaultPageSize = 50

// budgetDetails explains each reason a Budget is refused.
var budgetDetails = map[domain.BudgetRefusal]string{
	domain.BudgetNotARootCategory: "Only a top-level Category has a Budget; its sub-Categories count toward it.",
	domain.BudgetNegativeAmount:   "A Budget's amount can't be below zero.",
	domain.BudgetInvalidAmount: "A Budget's amount must be in the Household's Base currency, " +
		"with no more than its decimal places.",
	domain.BudgetNotFromJanuary: "A yearly Budget, or a switch between monthly and yearly, starts in a January: " +
		"a year is either monthly or yearly.",
	domain.BudgetNotMonthly: "Only a month with a monthly Budget has an override.",
}

// BudgetHandler implements the Budget operations of oas.Handler.
type BudgetHandler struct {
	budgets *app.Budgets
}

// NewBudgetHandler returns the Budget operations of the Planning HTTP
// adapter.
func NewBudgetHandler(budgets *app.Budgets) *BudgetHandler {
	return &BudgetHandler{budgets: budgets}
}

// ListBudgets implements listBudgets.
func (h *BudgetHandler) ListBudgets(ctx context.Context, params oas.ListBudgetsParams) (oas.ListBudgetsRes, error) {
	var after *app.BudgetCursor

	if c, ok := params.Cursor.Get(); ok {
		cursor, err := app.ParseBudgetCursor(c)
		if err != nil {
			p := httpapi.Problem(http.StatusBadRequest, InvalidCursorType, "Invalid cursor",
				"The cursor is not one this API handed out.")

			return new(oas.ListBudgetsBadRequest(p)), nil
		}

		after = &cursor
	}

	page, err := h.budgets.List(ctx, params.HouseholdID, after, int(params.Limit.Or(DefaultPageSize)))

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.ListBudgetsNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("list budgets: %w", err)
	}

	out := &oas.BudgetPage{Items: make([]oas.Budget, 0, len(page.Items))}

	for _, b := range page.Items {
		out.Items = append(out.Items, *budgetOut(b))
	}

	if page.Next != nil {
		out.NextCursor = oas.NewOptString(page.Next.String())
	}

	return out, nil
}

// GetBudget implements getBudget.
func (h *BudgetHandler) GetBudget(ctx context.Context, params oas.GetBudgetParams) (oas.GetBudgetRes, error) {
	b, err := h.budgets.Get(ctx, params.HouseholdID, params.CategoryID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrCategoryNotFound):
		return new(oas.GetBudgetNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("get budget: %w", err)
	}

	return budgetOut(b), nil
}

// ChangeBudget implements changeBudget.
func (h *BudgetHandler) ChangeBudget(ctx context.Context, req *oas.BudgetChange, params oas.ChangeBudgetParams,
) (oas.ChangeBudgetRes, error) {
	from, err := domain.ParseMonth(string(req.FromMonth))
	if err != nil {
		return badChange("from_month must be a month written YYYY-MM."), nil
	}

	change := app.BudgetChange{From: from, Period: domain.Period(req.Period)}

	if m, ok := req.Amount.Get(); ok {
		change.Amount = &domain.Money{Amount: m.Amount.Value, Currency: string(m.Currency)}
	}

	changed, err := h.budgets.Change(ctx, params.HouseholdID, params.CategoryID, change)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.ChangeBudgetNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, domain.ErrUnknownPeriod):
		return badChange("period must be MONTHLY or YEARLY."), nil
	}

	if refused := budgetRefused(err); refused != nil {
		return refused, nil
	}

	if err != nil {
		return nil, fmt.Errorf("change budget: %w", err)
	}

	return &oas.BudgetChanged{
		Budget: *budgetOut(changed.Budget), DroppedOverrides: overridesOut(changed.Dropped, changed.Currency),
	}, nil
}

// SetBudgetOverride implements setBudgetOverride.
func (h *BudgetHandler) SetBudgetOverride(ctx context.Context, req *oas.BudgetOverrideSetting,
	params oas.SetBudgetOverrideParams,
) (oas.SetBudgetOverrideRes, error) {
	m, err := domain.ParseMonth(params.Month)
	if err != nil {
		return new(oas.SetBudgetOverrideBadRequest(httpapi.Problem(http.StatusBadRequest, "", "",
			"The month must be written YYYY-MM."))), nil
	}

	b, err := h.budgets.SetOverride(ctx, params.HouseholdID, params.CategoryID, m,
		domain.Money{Amount: req.Amount.Amount.Value, Currency: string(req.Amount.Currency)})
	if errors.Is(err, app.ErrHouseholdNotFound) {
		return new(oas.SetBudgetOverrideNotFound(httpapi.NotFoundProblem())), nil
	}

	if refused := budgetRefused(err); refused != nil {
		return refused, nil
	}

	if err != nil {
		return nil, fmt.Errorf("set budget override: %w", err)
	}

	return budgetOut(b), nil
}

// ClearBudgetOverride implements clearBudgetOverride.
func (h *BudgetHandler) ClearBudgetOverride(ctx context.Context, params oas.ClearBudgetOverrideParams,
) (oas.ClearBudgetOverrideRes, error) {
	m, err := domain.ParseMonth(params.Month)
	if err != nil {
		return new(oas.ClearBudgetOverrideBadRequest(httpapi.Problem(http.StatusBadRequest, "", "",
			"The month must be written YYYY-MM."))), nil
	}

	err = h.budgets.ClearOverride(ctx, params.HouseholdID, params.CategoryID, m)
	if errors.Is(err, app.ErrHouseholdNotFound) {
		return new(oas.ClearBudgetOverrideNotFound(httpapi.NotFoundProblem())), nil
	}

	if refused := budgetRefused(err); refused != nil {
		return refused, nil
	}

	if err != nil {
		return nil, fmt.Errorf("clear budget override: %w", err)
	}

	return &oas.ClearBudgetOverrideNoContent{}, nil
}

// GetBudgetMonth implements getBudgetMonth.
func (h *BudgetHandler) GetBudgetMonth(ctx context.Context, params oas.GetBudgetMonthParams,
) (oas.GetBudgetMonthRes, error) {
	m, err := domain.ParseMonth(params.Month)
	if err != nil {
		return new(oas.GetBudgetMonthBadRequest(httpapi.Problem(http.StatusBadRequest, "", "",
			"The month must be written YYYY-MM."))), nil
	}

	view, err := h.budgets.Month(ctx, params.HouseholdID, m)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.GetBudgetMonthNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("budget month: %w", err)
	}

	return monthOut(view), nil
}

// GetBudgetYear implements getBudgetYear.
func (h *BudgetHandler) GetBudgetYear(ctx context.Context, params oas.GetBudgetYearParams,
) (oas.GetBudgetYearRes, error) {
	y, err := strconv.Atoi(params.Year)
	if err != nil {
		return new(oas.GetBudgetYearBadRequest(httpapi.Problem(http.StatusBadRequest, "", "",
			"The year must be written YYYY."))), nil
	}

	view, err := h.budgets.Year(ctx, params.HouseholdID, domain.Year(y))

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.GetBudgetYearNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("budget year: %w", err)
	}

	v := viewOut(view.View)

	return &oas.BudgetYear{
		Year: int32(view.Year), Currency: v.Currency, Income: v.Income, Expense: v.Expense, //nolint:gosec // four digits
		PlannedNet: v.PlannedNet, ActualNet: v.ActualNet, Uncategorised: v.Uncategorised, NotConverted: v.NotConverted,
	}, nil
}

func badChange(detail string) *oas.ChangeBudgetBadRequest {
	return new(oas.ChangeBudgetBadRequest(httpapi.Problem(http.StatusBadRequest, "", "", detail)))
}

// budgetRefused is the 422 for a refused Budget or Category, as a
// BudgetProblem; nil for any other error.
func budgetRefused(err error) *oas.BudgetProblem {
	problem := func(typ, title, detail string) *oas.BudgetProblem {
		p := httpapi.Problem(http.StatusUnprocessableEntity, typ, title, detail)

		return &oas.BudgetProblem{Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail}
	}

	if invalid, ok := errors.AsType[*domain.InvalidBudgetError](err); ok {
		out := problem(InvalidBudgetType, "Invalid Budget", budgetDetails[invalid.Reason])
		out.Reason = oas.NewOptString(string(invalid.Reason))

		return out
	}

	switch {
	case errors.Is(err, app.ErrInternalCategory):
		return problem(InternalCategoryType, "Internal Category",
			"Only an Income or Expense Category has a Budget; Internal Categories belong to the system.")
	case errors.Is(err, app.ErrCategoryNotFound):
		return problem(InvalidCategoryType, "Invalid Category", "The category_id isn't one of the Household's Categories.")
	default:
		return nil
	}
}

func budgetOut(b app.Budget) *oas.Budget {
	out := &oas.Budget{
		CategoryID: b.CategoryID,
		Changes:    make([]oas.BudgetChange, 0, len(b.Plan.Changes)),
		Overrides:  overridesOut(b.Plan.Overrides, b.Currency),
	}

	for _, c := range b.Plan.Changes {
		change := oas.BudgetChange{FromMonth: oas.MonthText(c.From.String()), Period: oas.BudgetPeriod(c.Period)}

		if c.Amount != nil {
			change.Amount = oas.NewOptMoney(moneyIn(*c.Amount, b.Currency))
		}

		out.Changes = append(out.Changes, change)
	}

	return out
}

func overridesOut(overrides []domain.Override, c sharedkernel.Currency) []oas.BudgetOverride {
	out := make([]oas.BudgetOverride, 0, len(overrides))
	for _, o := range overrides {
		out = append(out, oas.BudgetOverride{Month: oas.MonthText(o.Month.String()), Amount: moneyIn(o.Amount, c)})
	}

	return out
}

func monthOut(m app.MonthView) *oas.BudgetMonth {
	v := viewOut(m.View)

	return &oas.BudgetMonth{
		Month: oas.MonthText(m.Month.String()), Currency: v.Currency, Income: v.Income, Expense: v.Expense,
		PlannedNet: v.PlannedNet, ActualNet: v.ActualNet, Uncategorised: v.Uncategorised, NotConverted: v.NotConverted,
	}
}

// viewOut is the month and the year views' shared shape, as the month's.
func viewOut(v app.View) *oas.BudgetMonth {
	money := func(d sharedkernel.Decimal) oas.Money { return moneyIn(d, v.Currency) }

	out := &oas.BudgetMonth{
		Currency:      oas.CurrencyCode(v.Currency.Code()),
		Income:        sideOut(v.Income, v.Currency),
		Expense:       sideOut(v.Expense, v.Currency),
		PlannedNet:    money(v.PlannedNet),
		ActualNet:     money(v.ActualNet),
		Uncategorised: oas.MoneyFlow{MoneyIn: money(v.Uncategorised.MoneyIn), MoneyOut: money(v.Uncategorised.MoneyOut)},
		NotConverted:  make([]oas.NotConverted, 0, len(v.NotConverted)),
	}

	for _, f := range v.NotConverted {
		c, err := sharedkernel.ParseCurrency(f.Currency)
		if err != nil {
			continue // a Posting's currency is always one the Ledger knows
		}

		out.NotConverted = append(out.NotConverted, oas.NotConverted{
			Currency: oas.CurrencyCode(f.Currency), MoneyIn: moneyIn(f.MoneyIn, c), MoneyOut: moneyIn(f.MoneyOut, c),
		})
	}

	return out
}

func sideOut(s app.Side, c sharedkernel.Currency) oas.BudgetSide {
	out := oas.BudgetSide{
		PlannedTotal: moneyIn(s.PlannedTotal, c),
		ActualTotal:  moneyIn(s.ActualTotal, c),
		Categories:   make([]oas.BudgetRoot, 0, len(s.Categories)),
	}

	for _, r := range s.Categories {
		root := oas.BudgetRoot{
			CategoryID: r.CategoryID, Name: r.Name, Overridden: r.Overridden, Actual: moneyIn(r.Actual, c),
			Children: nodesOut(r.Children, c),
		}

		if r.Period != "" {
			root.Period = oas.NewNilString(string(r.Period))
		} else {
			root.Period.SetToNull()
		}

		if r.Planned != nil {
			root.Planned = oas.NewOptMoney(moneyIn(*r.Planned, c))
		}

		if r.Remaining != nil {
			root.Remaining = oas.NewOptMoney(moneyIn(*r.Remaining, c))
		}

		out.Categories = append(out.Categories, root)
	}

	return out
}

func nodesOut(nodes []app.Node, c sharedkernel.Currency) []oas.BudgetNode {
	out := make([]oas.BudgetNode, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, oas.BudgetNode{
			CategoryID: n.CategoryID, Name: n.Name, Actual: moneyIn(n.Actual, c), Children: nodesOut(n.Children, c),
		})
	}

	return out
}

// moneyIn writes the amount in the currency, with its decimal places.
func moneyIn(d sharedkernel.Decimal, c sharedkernel.Currency) oas.Money {
	return oas.Money{
		Amount:   amount.Amount{Value: d, Places: int32(c.Decimals())}, //nolint:gosec // at most 18 places
		Currency: oas.CurrencyCode(c.Code()),
	}
}
