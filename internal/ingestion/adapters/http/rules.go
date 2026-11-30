package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/ingestion/app"
	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// Problem types for a Rule that is refused.
const (
	// InvalidRuleType is for a Rule definition the domain refuses; its
	// reason says why.
	InvalidRuleType = "/problems/invalid-rule"
	// RuleNameTakenType is for a name another of the Household's Rules has.
	RuleNameTakenType = "/problems/rule-name-taken"
	// NotYetSupportedType is for a request to apply a Rule to Accepted
	// Transactions, which rules-and-suggestions ticket 04 builds.
	NotYetSupportedType = "/problems/not-yet-supported"
)

// ruleDetails explains each reason a Rule is refused.
var ruleDetails = map[domain.RuleRefusal]string{
	domain.RuleNoTextCondition:       "A Rule needs a party or a description condition.",
	domain.RuleEmptyValue:            "A party or description condition needs a value that isn't blank.",
	domain.RuleDirectionCategoryKind: "IN can't go with an Expense Category, nor OUT with an Income one.",
	domain.RuleUnknownAccount:        "The account_id isn't one of the Household's Accounts.",
	domain.RuleInvalidName:           "The name must be 1 to 100 characters, not counting spaces around it.",
	domain.RuleUnknownOperator:       "The operator must be EQUALS, CONTAINS or STARTS_WITH.",
	domain.RuleUnknownDirection:      "The direction must be IN or OUT.",
}

// RuleHandler implements the Rule operations of oas.Handler.
type RuleHandler struct {
	rules *app.Rules
}

// NewRuleHandler returns the Rule operations of the Ingestion HTTP adapter.
func NewRuleHandler(rules *app.Rules) *RuleHandler {
	return &RuleHandler{rules: rules}
}

// ListRules implements listRules.
func (h *RuleHandler) ListRules(ctx context.Context, params oas.ListRulesParams) (oas.ListRulesRes, error) {
	var after *app.RuleCursor

	if c, ok := params.Cursor.Get(); ok {
		cursor, err := app.ParseRuleCursor(c)
		if err != nil {
			p := httpapi.Problem(http.StatusBadRequest, InvalidCursorType, "Invalid cursor", "The cursor is not one this API handed out.")

			return new(oas.ListRulesBadRequest(p)), nil
		}

		after = &cursor
	}

	page, err := h.rules.List(ctx, params.HouseholdID, after, int(params.Limit.Or(DefaultPageSize)))

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.ListRulesNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("list rules: %w", err)
	}

	out := &oas.RulePage{Items: make([]oas.Rule, 0, len(page.Items))}
	for _, r := range page.Items {
		out.Items = append(out.Items, *ruleOut(r))
	}

	if page.Next != nil {
		out.NextCursor = oas.NewOptString(page.Next.String())
	}

	return out, nil
}

// CreateRule implements createRule.
func (h *RuleHandler) CreateRule(ctx context.Context, req *oas.RuleCreation, params oas.CreateRuleParams,
) (oas.CreateRuleRes, error) {
	created, err := h.rules.Create(ctx, params.HouseholdID, app.NewRule{
		Name: string(req.Name), Enabled: req.Enabled, Conditions: conditionsIn(req.Conditions), CategoryID: req.CategoryID,
		ApplyRetroactively: req.ApplyRetroactively.Value, ExpectedCount: countIn(req.ExpectedCount),
	})

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.CreateRuleNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrApplyNotSupported):
		return new(oas.CreateRuleBadRequest(notYetSupported())), nil
	case errors.Is(err, app.ErrRuleNameTaken):
		return new(oas.CreateRuleConflict(nameTaken(string(req.Name)))), nil
	}

	if refused := ruleRefused(err); refused != nil {
		return refused, nil
	}

	if err != nil {
		return nil, fmt.Errorf("create rule: %w", err)
	}

	return &oas.RuleWritten{Rule: *ruleOut(created)}, nil
}

// GetRule implements getRule.
func (h *RuleHandler) GetRule(ctx context.Context, params oas.GetRuleParams) (oas.GetRuleRes, error) {
	r, err := h.rules.Get(ctx, params.HouseholdID, params.RuleID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrRuleNotFound):
		return new(oas.GetRuleNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("get rule: %w", err)
	}

	return ruleOut(r), nil
}

// ChangeRule implements changeRule.
func (h *RuleHandler) ChangeRule(ctx context.Context, req *oas.RuleChange, params oas.ChangeRuleParams,
) (oas.ChangeRuleRes, error) {
	change := app.RuleChange{
		ApplyRetroactively: req.ApplyRetroactively.Value, ExpectedCount: countIn(req.ExpectedCount),
	}

	if v, ok := req.Name.Get(); ok {
		change.Name = new(string(v))
	}

	if v, ok := req.Enabled.Get(); ok {
		change.Enabled = &v
	}

	if v, ok := req.Conditions.Get(); ok {
		change.Conditions = new(conditionsIn(v))
	}

	if v, ok := req.CategoryID.Get(); ok {
		change.CategoryID = &v
	}

	changed, err := h.rules.Change(ctx, params.HouseholdID, params.RuleID, change)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrRuleNotFound):
		return new(oas.ChangeRuleNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrApplyNotSupported):
		return new(oas.ChangeRuleBadRequest(notYetSupported())), nil
	case errors.Is(err, app.ErrRuleNameTaken):
		return new(oas.ChangeRuleConflict(nameTaken(string(req.Name.Value)))), nil
	}

	if refused := ruleRefused(err); refused != nil {
		return refused, nil
	}

	if err != nil {
		return nil, fmt.Errorf("change rule: %w", err)
	}

	return &oas.RuleWritten{Rule: *ruleOut(changed)}, nil
}

// DeleteRule implements deleteRule.
func (h *RuleHandler) DeleteRule(ctx context.Context, params oas.DeleteRuleParams) (oas.DeleteRuleRes, error) {
	err := h.rules.Delete(ctx, params.HouseholdID, params.RuleID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound), errors.Is(err, app.ErrRuleNotFound):
		return new(oas.DeleteRuleNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("delete rule: %w", err)
	}

	return &oas.DeleteRuleNoContent{}, nil
}

// ruleRefused is the 422 for a refused Rule or Category, as a RuleProblem;
// nil for any other error. It is both a createRule and a changeRule
// response.
func ruleRefused(err error) *oas.RuleProblem {
	problem := func(typ, title, detail string) *oas.RuleProblem {
		p := httpapi.Problem(http.StatusUnprocessableEntity, typ, title, detail)

		return &oas.RuleProblem{Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail}
	}

	if invalid, ok := errors.AsType[*domain.InvalidRuleError](err); ok {
		out := problem(InvalidRuleType, "Invalid Rule", ruleDetails[invalid.Reason])
		out.Reason = oas.NewOptString(string(invalid.Reason))

		return out
	}

	switch {
	case errors.Is(err, app.ErrInternalCategory):
		return problem(InternalCategoryType, "Internal Category",
			"A Rule suggests an Income or Expense Category; Internal Categories belong to the system.")
	case errors.Is(err, app.ErrCategoryNotFound), errors.Is(err, domain.ErrRuleCategoryRequired):
		return problem(InvalidCategoryType, "Invalid Category", "The category_id isn't one of the Household's Categories.")
	default:
		return nil
	}
}

func notYetSupported() oas.Problem {
	return httpapi.Problem(http.StatusBadRequest, NotYetSupportedType, "Not yet supported",
		"Applying a Rule to Accepted Transactions, and changing its conditions or Category, aren't supported yet.")
}

// nameTaken names the refused name as the domain keeps it, trimmed.
func nameTaken(name string) oas.Problem {
	return httpapi.Problem(http.StatusConflict, RuleNameTakenType, "Rule name taken",
		`The Household already has a Rule named "`+strings.TrimSpace(name)+`", ignoring case and accents.`)
}

func countIn(c oas.OptInt32) *int {
	if v, ok := c.Get(); ok {
		return new(int(v))
	}

	return nil
}

// conditionsIn passes values the API doesn't know on as they are, so the
// domain refuses them as unknown.
func conditionsIn(c oas.RuleConditions) domain.RuleConditions {
	out := domain.RuleConditions{
		Direction: domain.Direction(c.Direction.Value),
		AccountID: c.AccountID.Value,
	}

	if v, ok := c.Party.Get(); ok {
		out.Party = &domain.TextCondition{Operator: domain.TextOperator(v.Operator), Value: v.Value}
	}

	if v, ok := c.Description.Get(); ok {
		out.Description = &domain.TextCondition{Operator: domain.TextOperator(v.Operator), Value: v.Value}
	}

	return out
}

func conditionsOut(c domain.RuleConditions) oas.RuleConditions {
	var out oas.RuleConditions

	if c.Party != nil {
		out.Party = oas.NewOptTextCondition(oas.TextCondition{Operator: string(c.Party.Operator), Value: c.Party.Value})
	}

	if c.Description != nil {
		out.Description = oas.NewOptTextCondition(oas.TextCondition{
			Operator: string(c.Description.Operator), Value: c.Description.Value,
		})
	}

	if c.AccountID != uuid.Nil {
		out.AccountID = oas.NewOptUUID(c.AccountID)
	}

	if c.Direction != "" {
		out.Direction = oas.NewOptString(string(c.Direction))
	}

	return out
}

func ruleOut(r app.Rule) *oas.Rule {
	return &oas.Rule{
		RuleID:     r.ID,
		Name:       oas.RuleName(r.Name),
		Enabled:    r.Enabled,
		Conditions: conditionsOut(r.Conditions),
		CategoryID: r.CategoryID,
		CreatedAt:  r.CreatedAt,
		UpdatedAt:  r.UpdatedAt,
	}
}
