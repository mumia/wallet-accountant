package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider"
)

// TextOperator is how a Rule's text condition compares a row's text with
// its value, both normalised (Normalise).
type TextOperator string

// The text operators.
const (
	OperatorEquals     TextOperator = "EQUALS"
	OperatorContains   TextOperator = "CONTAINS"
	OperatorStartsWith TextOperator = "STARTS_WITH"
)

// TextCondition is a condition on a row's Party or description.
type TextCondition struct {
	Operator TextOperator `json:"operator"`
	Value    string       `json:"value"`
}

// holds reports whether the text meets the condition, both normalised. An
// empty text (a row with no Party) never does.
func (c TextCondition) holds(text string) bool {
	text, value := Normalise(text), Normalise(c.Value)
	if text == "" {
		return false
	}

	switch c.Operator {
	case OperatorEquals:
		return text == value
	case OperatorContains:
		return strings.Contains(text, value)
	case OperatorStartsWith:
		return strings.HasPrefix(text, value)
	default:
		return false
	}
}

// RuleConditions are a Rule's conditions; a Rule matches a row when every
// one it has holds. Party and Description are nil, AccountID the zero ID and
// Direction empty when the Rule has no such condition.
type RuleConditions struct {
	Party       *TextCondition  `json:"party,omitempty"`
	Description *TextCondition  `json:"description,omitempty"`
	AccountID   sharedkernel.ID `json:"accountid,omitzero"`
	Direction   Direction       `json:"direction,omitempty"`
}

// Matches reports whether every condition holds for the row: its Party and
// description compared normalised, its Account, and its direction
// (DirectionOf: a zero amount is money out). A row with no Party never
// meets a Party condition.
func (c RuleConditions) Matches(row ImportedTransactionState) bool {
	switch {
	case c.Party != nil && !c.Party.holds(row.Party):
		return false
	case c.Description != nil && !c.Description.holds(row.Description):
		return false
	case c.AccountID != sharedkernel.NilID && c.AccountID != row.AccountID:
		return false
	case c.Direction != "" && c.Direction != DirectionOf(row.Amount):
		return false
	default:
		return true
	}
}

// CategoryKind is the kind of a Category a Rule names, as Ingestion needs
// it (ADR-0004).
type CategoryKind string

// The Category kinds.
const (
	CategoryIncome   CategoryKind = "INCOME"
	CategoryExpense  CategoryKind = "EXPENSE"
	CategoryInternal CategoryKind = "INTERNAL"
)

// Fits reports whether a Category of the kind may be suggested for, or
// applied to, a row with the amount: an Expense Category never for money
// in, an Income Category never for money out; a zero amount takes either
// (ADR-0004).
func Fits(kind CategoryKind, amount sharedkernel.Decimal) bool {
	switch kind {
	case CategoryExpense:
		return !amount.IsPositive()
	case CategoryIncome:
		return !amount.IsNegative()
	default:
		return true
	}
}

// RuleRefusal is why a Rule's definition is refused: the contract's names.
type RuleRefusal string

// The reasons a Rule is refused.
const (
	// RuleNoTextCondition: neither a Party nor a description condition.
	RuleNoTextCondition RuleRefusal = "NO_TEXT_CONDITION"
	// RuleEmptyValue: a text condition's value is empty once normalised.
	RuleEmptyValue RuleRefusal = "EMPTY_VALUE"
	// RuleDirectionCategoryKind: a direction its Category's kind
	// contradicts, IN with Expense or OUT with Income.
	RuleDirectionCategoryKind RuleRefusal = "DIRECTION_CATEGORY_KIND"
	// RuleUnknownAccount: an Account condition naming an Account that isn't
	// the Household's.
	RuleUnknownAccount RuleRefusal = "UNKNOWN_ACCOUNT"
	// RuleInvalidName: a name blank or longer than RuleNameMaxLength once
	// trimmed.
	RuleInvalidName RuleRefusal = "INVALID_NAME"
	// RuleUnknownOperator: a text condition's operator isn't one of the
	// TextOperators.
	RuleUnknownOperator RuleRefusal = "UNKNOWN_OPERATOR"
	// RuleUnknownDirection: a direction that isn't IN or OUT.
	RuleUnknownDirection RuleRefusal = "UNKNOWN_DIRECTION"
)

var (
	// ErrInvalidRule is returned, as an *InvalidRuleError, for a Rule
	// definition that is refused.
	ErrInvalidRule = errors.New("invalid rule")
	// ErrRuleAlreadyCreated is returned for creating a Rule twice.
	ErrRuleAlreadyCreated = errors.New("rule already created")
	// ErrRuleNotCreated is returned for a command to a Rule that doesn't
	// exist, or was deleted.
	ErrRuleNotCreated = errors.New("rule not created")
	// ErrRuleCategoryRequired is returned for a Rule without a Category.
	ErrRuleCategoryRequired = errors.New("rule category required")
)

// InvalidRuleError is a Rule definition refused, and why.
type InvalidRuleError struct {
	Reason RuleRefusal
}

func (e *InvalidRuleError) Error() string { return fmt.Sprintf("%s: %s", ErrInvalidRule, e.Reason) }

func (e *InvalidRuleError) Unwrap() error { return ErrInvalidRule }

func refused(reason RuleRefusal) error { return &InvalidRuleError{Reason: reason} }

// RuleNameMaxLength is the longest Rule name, in characters.
const RuleNameMaxLength = 100

// RuleState is a Rule's fold. A deleted Rule keeps its last definition.
type RuleState struct {
	Created    bool
	Deleted    bool
	Name       string
	Enabled    bool
	Conditions RuleConditions
	CategoryID sharedkernel.ID
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Live reports whether the Rule exists and isn't deleted.
func (s RuleState) Live() bool { return s.Created && !s.Deleted }

// RuleCategory is what a Rule's Decider knows of the Category it names: its
// kind, looked up by the application service.
type RuleCategory struct {
	ID   sharedkernel.ID
	Kind CategoryKind
}

type (
	// RuleCommand is a command to a Rule.
	RuleCommand interface{ isRuleCommand() }

	// CreateRule creates a Rule. AccountKnown says whether the Account
	// condition, if there is one, names an Account of the Household.
	CreateRule struct {
		Name         string
		Enabled      bool
		Conditions   RuleConditions
		Category     RuleCategory
		AccountKnown bool
	}

	// ChangeRule changes what is given: a nil field keeps its value.
	// Category's kind is that of the Category the Rule ends up with, and
	// AccountKnown is as for CreateRule, for the conditions it ends up
	// with.
	ChangeRule struct {
		Name         *string
		Enabled      *bool
		Conditions   *RuleConditions
		Category     RuleCategory
		AccountKnown bool
	}

	// DeleteRule deletes the Rule. It never touches Accepted Transactions.
	DeleteRule struct{}
)

func (CreateRule) isRuleCommand() {}
func (ChangeRule) isRuleCommand() {}
func (DeleteRule) isRuleCommand() {}

type (
	// RuleEvent is a Rule's event.
	RuleEvent interface{ isRuleEvent() }

	// RuleCreated is recorded when a Rule is created.
	RuleCreated struct {
		Name       string          `json:"name"`
		Enabled    bool            `json:"enabled"`
		Conditions RuleConditions  `json:"conditions"`
		CategoryID sharedkernel.ID `json:"categoryid"`
	}

	// RuleChanged is recorded when any of a Rule's name, conditions,
	// Category or enabled flag changes, with all four as they now are.
	RuleChanged struct {
		Name       string          `json:"name"`
		Enabled    bool            `json:"enabled"`
		Conditions RuleConditions  `json:"conditions"`
		CategoryID sharedkernel.ID `json:"categoryid"`
	}

	// RuleDeleted is recorded when a Rule is deleted.
	RuleDeleted struct{}
)

func (RuleCreated) isRuleEvent() {}
func (RuleChanged) isRuleEvent() {}
func (RuleDeleted) isRuleEvent() {}

// Rule is the Rule Decider.
var Rule = decider.Decider[RuleState, RuleCommand, RuleEvent]{
	Decide: decideRule,
	Evolve: evolveRule,
}

func decideRule(s RuleState, c RuleCommand) ([]RuleEvent, error) {
	switch c := c.(type) {
	case CreateRule:
		return createRule(s, c)
	case ChangeRule:
		return changeRule(s, c)
	case DeleteRule:
		if !s.Live() {
			return nil, ErrRuleNotCreated
		}

		return []RuleEvent{RuleDeleted{}}, nil
	default:
		return nil, nil
	}
}

func createRule(s RuleState, c CreateRule) ([]RuleEvent, error) {
	if s.Created {
		return nil, ErrRuleAlreadyCreated
	}

	name, err := ruleName(c.Name)
	if err != nil {
		return nil, err
	}

	conditions, err := validRule(c.Conditions, c.Category, c.AccountKnown)
	if err != nil {
		return nil, err
	}

	return []RuleEvent{RuleCreated{
		Name: name, Enabled: c.Enabled, Conditions: conditions, CategoryID: c.Category.ID,
	}}, nil
}

// changeRule records the Rule as it ends up, validated as a whole; a
// change that changes nothing records nothing.
func changeRule(s RuleState, c ChangeRule) ([]RuleEvent, error) {
	if !s.Live() {
		return nil, ErrRuleNotCreated
	}

	next := RuleChanged{Name: s.Name, Enabled: s.Enabled, Conditions: s.Conditions, CategoryID: c.Category.ID}

	if c.Name != nil {
		name, err := ruleName(*c.Name)
		if err != nil {
			return nil, err
		}

		next.Name = name
	}

	if c.Enabled != nil {
		next.Enabled = *c.Enabled
	}

	if c.Conditions != nil {
		next.Conditions = *c.Conditions
	}

	conditions, err := validRule(next.Conditions, c.Category, c.AccountKnown)
	if err != nil {
		return nil, err
	}

	next.Conditions = conditions

	if next.Name == s.Name && next.Enabled == s.Enabled && next.CategoryID == s.CategoryID &&
		next.Conditions.Equal(s.Conditions) {
		return nil, nil
	}

	return []RuleEvent{next}, nil
}

// ruleName is a Rule name trimmed, refused when blank or too long.
// Uniqueness within the Household is the fold store's.
func ruleName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > RuleNameMaxLength {
		return "", refused(RuleInvalidName)
	}

	return name, nil
}

// ValidRuleDefinition checks a Rule's definition as creating one does, and
// returns its conditions as a Rule keeps them: a preview is refused as a
// Rule would be.
func ValidRuleDefinition(c RuleConditions, category RuleCategory, accountKnown bool) (RuleConditions, error) {
	return validRule(c, category, accountKnown)
}

// validRule checks a Rule's definition (rules-and-suggestions spec
// "Rules"): at least one text condition, each with a known operator and a
// value left once normalised; a known direction its Category's kind
// doesn't contradict; and an Account condition naming one of the
// Household's Accounts. Text values are kept as given, trimmed.
func validRule(c RuleConditions, category RuleCategory, accountKnown bool) (RuleConditions, error) {
	if category.ID == sharedkernel.NilID {
		return RuleConditions{}, ErrRuleCategoryRequired
	}

	if c.Party == nil && c.Description == nil {
		return RuleConditions{}, refused(RuleNoTextCondition)
	}

	for _, t := range []**TextCondition{&c.Party, &c.Description} {
		if *t == nil {
			continue
		}

		switch (*t).Operator {
		case OperatorEquals, OperatorContains, OperatorStartsWith:
		default:
			return RuleConditions{}, refused(RuleUnknownOperator)
		}

		if Normalise((*t).Value) == "" {
			return RuleConditions{}, refused(RuleEmptyValue)
		}

		*t = &TextCondition{Operator: (*t).Operator, Value: strings.TrimSpace((*t).Value)}
	}

	switch {
	case c.Direction != "" && c.Direction != DirectionIn && c.Direction != DirectionOut:
		return RuleConditions{}, refused(RuleUnknownDirection)
	case c.Direction == DirectionIn && category.Kind == CategoryExpense,
		c.Direction == DirectionOut && category.Kind == CategoryIncome:
		return RuleConditions{}, refused(RuleDirectionCategoryKind)
	case c.AccountID != sharedkernel.NilID && !accountKnown:
		return RuleConditions{}, refused(RuleUnknownAccount)
	}

	return c, nil
}

// Equal reports whether both have the same conditions.
func (c RuleConditions) Equal(o RuleConditions) bool {
	return sameText(c.Party, o.Party) && sameText(c.Description, o.Description) &&
		c.AccountID == o.AccountID && c.Direction == o.Direction
}

func sameText(a, b *TextCondition) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

func evolveRule(s RuleState, e decider.Envelope[RuleEvent]) RuleState {
	switch ev := e.Event.(type) {
	case RuleCreated:
		s.Created, s.CreatedAt = true, e.Time
		s.Name, s.Enabled, s.Conditions, s.CategoryID = ev.Name, ev.Enabled, ev.Conditions, ev.CategoryID
	case RuleChanged:
		s.Name, s.Enabled, s.Conditions, s.CategoryID = ev.Name, ev.Enabled, ev.Conditions, ev.CategoryID
	case RuleDeleted:
		s.Deleted = true
	}

	s.UpdatedAt = e.Time

	return s
}
