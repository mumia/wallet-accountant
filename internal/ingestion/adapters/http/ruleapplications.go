package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/ingestion/app"
	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

func invalidCursor() oas.Problem {
	return httpapi.Problem(http.StatusBadRequest, InvalidCursorType, "Invalid cursor", "The cursor is not one this API handed out.")
}

// PreviewRule implements previewRule.
func (h *RuleHandler) PreviewRule(ctx context.Context, req *oas.RulePreviewRequest, params oas.PreviewRuleParams,
) (oas.PreviewRuleRes, error) {
	var after *app.ImportedCursor

	if c, ok := params.Cursor.Get(); ok {
		cursor, err := app.ParseImportedCursor(c)
		if err != nil {
			return new(oas.PreviewRuleBadRequest(invalidCursor())), nil
		}

		after = &cursor
	}

	preview := app.RulePreviewRequest{Conditions: conditionsIn(req.Conditions), CategoryID: req.CategoryID}
	if id, ok := req.RuleID.Get(); ok {
		preview.RuleID = &id
	}

	got, err := h.rules.Preview(ctx, params.HouseholdID, preview, after, int(params.Limit.Or(DefaultPageSize)))

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrRuleNotFound):
		return new(oas.PreviewRuleNotFound(httpapi.NotFoundProblem())), nil
	case err == nil:
	default:
		if refused := ruleRefused(err); refused != nil {
			return refused, nil
		}

		return nil, fmt.Errorf("preview rule: %w", err)
	}

	out := &oas.RulePreview{
		Count: int32(got.Count), //nolint:gosec // a Household's Transactions
		Items: make([]oas.RulePreviewItem, 0, len(got.Items)),
	}

	for _, i := range got.Items {
		item, err := previewItemOut(i)
		if err != nil {
			return nil, fmt.Errorf("preview rule: %w", err)
		}

		out.Items = append(out.Items, item)
	}

	if got.Next != nil {
		out.NextCursor = oas.NewOptString(got.Next.String())
	}

	return out, nil
}

func previewItemOut(i app.PreviewItem) (oas.RulePreviewItem, error) {
	s := i.Row

	a, err := money(s.Amount, s.Currency)
	if err != nil {
		return oas.RulePreviewItem{}, err
	}

	out := oas.RulePreviewItem{
		ImportedTransactionID: i.ImportedTransactionID,
		TransactionID:         s.TransactionID,
		AccountID:             s.AccountID,
		BookingDate:           s.BookingDate,
		Amount:                a,
		Description:           s.Description,
		CurrentCategoryID:     i.CurrentCategoryID,
		CurrentSource:         sourceOut(s.Source),
		NewCategoryID:         i.NewCategoryID,
		OverlappingRuleIds:    i.OverlappingRuleIDs,
	}

	if out.OverlappingRuleIds == nil {
		out.OverlappingRuleIds = []uuid.UUID{}
	}

	if s.Party != "" {
		out.Party = oas.NewOptString(s.Party)
	}

	return out, nil
}

// sourceOut is a Category source as the API writes it; absent when there
// is none.
func sourceOut(s domain.CategorySource) oas.OptCategorySource {
	if s.Kind == "" {
		return oas.OptCategorySource{}
	}

	return oas.NewOptCategorySource(oas.CategorySource{Kind: string(s.Kind), RuleIds: s.RuleIDs})
}

// ListRuleApplications implements listRuleApplications.
func (h *RuleHandler) ListRuleApplications(ctx context.Context, params oas.ListRuleApplicationsParams,
) (oas.ListRuleApplicationsRes, error) {
	var after *app.RuleApplicationCursor

	if c, ok := params.Cursor.Get(); ok {
		cursor, err := app.ParseRuleApplicationCursor(c)
		if err != nil {
			return new(oas.ListRuleApplicationsBadRequest(invalidCursor())), nil
		}

		after = &cursor
	}

	var rule *uuid.UUID
	if id, ok := params.RuleID.Get(); ok {
		rule = &id
	}

	items, next, err := h.applications.List(ctx, params.HouseholdID, rule, after, int(params.Limit.Or(DefaultPageSize)))

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.ListRuleApplicationsNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("list rule applications: %w", err)
	}

	out := &oas.RuleApplicationPage{Items: make([]oas.RuleApplication, 0, len(items))}
	for _, a := range items {
		out.Items = append(out.Items, applicationOut(a))
	}

	if next != nil {
		out.NextCursor = oas.NewOptString(next.String())
	}

	return out, nil
}

func applicationOut(a app.RuleApplication) oas.RuleApplication {
	out := oas.RuleApplication{
		RuleApplicationID: a.ID,
		RuleID:            a.RuleID,
		AppliedAt:         a.AppliedAt,
		AppliedBy:         a.AppliedBy,
		Count:             int32(a.Count), //nolint:gosec // a Household's Transactions
	}

	if a.Undone {
		out.UndoneAt, out.UndoneBy = oas.NewOptDateTime(a.UndoneAt), oas.NewOptUUID(a.UndoneBy)
	}

	return out
}

// ListRuleApplicationItems implements listRuleApplicationItems.
func (h *RuleHandler) ListRuleApplicationItems(ctx context.Context, params oas.ListRuleApplicationItemsParams,
) (oas.ListRuleApplicationItemsRes, error) {
	var after *int

	if c, ok := params.Cursor.Get(); ok {
		position, err := app.ParsePositionCursor(c)
		if err != nil {
			return new(oas.ListRuleApplicationItemsBadRequest(invalidCursor())), nil
		}

		after = &position
	}

	items, next, err := h.applications.Items(ctx, params.HouseholdID, params.RuleApplicationID, after,
		int(params.Limit.Or(DefaultPageSize)))

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrRuleApplicationNotFound):
		return new(oas.ListRuleApplicationItemsNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("list rule application items: %w", err)
	}

	out := &oas.RuleApplicationItemPage{Items: make([]oas.RuleApplicationItem, 0, len(items))}

	for _, i := range items {
		out.Items = append(out.Items, oas.RuleApplicationItem{
			ImportedTransactionID: i.ImportedTransactionID,
			TransactionID:         i.TransactionID,
			PreviousCategoryID:    i.PreviousCategoryID,
			PreviousSource:        sourceOut(i.PreviousCategorySource()),
			AppliedCategoryID:     i.AppliedCategoryID,
			Outcome:               string(i.Outcome),
		})
	}

	if next != nil {
		out.NextCursor = oas.NewOptString(app.PositionCursor(*next))
	}

	return out, nil
}

// UndoRuleApplication implements undoRuleApplication.
func (h *RuleHandler) UndoRuleApplication(ctx context.Context, params oas.UndoRuleApplicationParams,
) (oas.UndoRuleApplicationRes, error) {
	undone, err := h.applications.Undo(ctx, params.HouseholdID, params.RuleApplicationID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrRuleApplicationNotFound):
		return new(oas.UndoRuleApplicationNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrRuleApplicationUndone):
		return new(oas.UndoRuleApplicationConflict(httpapi.Problem(http.StatusConflict, RuleApplicationUndoneType,
			"Rule application already undone", "A Rule application is undone once."))), nil
	case err != nil:
		return nil, fmt.Errorf("undo rule application: %w", err)
	}

	return &oas.RuleApplicationUndo{
		RuleApplication: applicationOut(undone.Application),
		Restored:        int32(undone.Restored), //nolint:gosec // a Household's Transactions
		Skipped:         int32(undone.Skipped),  //nolint:gosec // a Household's Transactions
	}, nil
}
