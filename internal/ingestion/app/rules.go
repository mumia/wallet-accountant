package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// Stream type and event types of the Rule aggregate (ADR-0015).
const (
	RuleStreamType  = "ingestion.rule"
	RuleCreatedType = "io.walletaccountant.ingestion.rule.created.v1"
	RuleChangedType = "io.walletaccountant.ingestion.rule.changed.v1"
	RuleDeletedType = "io.walletaccountant.ingestion.rule.deleted.v1"
)

var (
	// ErrRuleNotFound is returned for a Rule that isn't the Household's, or
	// was deleted.
	ErrRuleNotFound = errors.New("rule not found")
	// ErrRuleNameTaken is returned for a Rule name another of the
	// Household's Rules has, ignoring case and accents. The fold store's
	// unique index decides it.
	ErrRuleNameTaken = errors.New("rule name taken")
	// ErrApplyNotSupported is returned for a Rule command that would apply
	// the Rule to Accepted Transactions: rules-and-suggestions ticket 04
	// builds it.
	ErrApplyNotSupported = errors.New("applying a rule to accepted transactions is not supported yet")
)

// CategoryInfo is what Ingestion knows of a Category: its name and kind.
type CategoryInfo struct {
	Name string
	Kind domain.CategoryKind
}

// LedgerCategories is the Ledger port Ingestion reads Categories through.
type LedgerCategories interface {
	// Categories returns every Category of the Household the transaction
	// is set to, Internal Categories included, by ID.
	Categories(ctx context.Context, tx *eventstore.Tx) (map[uuid.UUID]CategoryInfo, error)
}

// RuleAggregate is the Rule Decider wired to the runtime.
type RuleAggregate = eventstore.Aggregate[domain.RuleState, domain.RuleCommand, domain.RuleEvent]

// NewRuleAggregate wires the Rule Decider to its fold store.
func NewRuleAggregate(folds eventstore.FoldStore[domain.RuleState]) RuleAggregate {
	codec := eventstore.NewCodec[domain.RuleEvent](Source)
	eventstore.Register[domain.RuleEvent, domain.RuleCreated](codec, RuleCreatedType)
	eventstore.Register[domain.RuleEvent, domain.RuleChanged](codec, RuleChangedType)
	eventstore.Register[domain.RuleEvent, domain.RuleDeleted](codec, RuleDeletedType)

	return RuleAggregate{
		StreamType:        RuleStreamType,
		Decider:           domain.Rule,
		Codec:             codec,
		Folds:             folds,
		FoldSchemaVersion: 1,
	}
}

// Rule is a Rule as the API sees it.
type Rule struct {
	ID uuid.UUID
	domain.RuleState
}

// RuleCursor is where a page of Rules starts: just after this one, in the
// order of their normalised names, then IDs.
type RuleCursor struct {
	NameKey string
	ID      uuid.UUID
}

// RulePage is a page of Rules; Next is nil on the last page.
type RulePage struct {
	Items []Rule
	Next  *RuleCursor
}

// RuleReader reads the Household's Rule folds.
type RuleReader interface {
	// Rules returns up to limit of the Household's Rules that aren't
	// deleted, after the cursor (nil: from the first), by normalised name
	// and then ID.
	Rules(ctx context.Context, tx *eventstore.Tx, after *RuleCursor, limit int) ([]Rule, error)
	// EnabledRules returns every enabled Rule of the Household that isn't
	// deleted.
	EnabledRules(ctx context.Context, tx *eventstore.Tx) ([]Rule, error)
}

// NewRule is the request to create a Rule. ApplyRetroactively and
// ExpectedCount ask for an apply, which isn't supported yet.
type NewRule struct {
	Name               string
	Enabled            bool
	Conditions         domain.RuleConditions
	CategoryID         uuid.UUID
	ApplyRetroactively bool
	ExpectedCount      *int
}

// RuleChange is the request to change a Rule: a nil field keeps its
// value. ApplyRetroactively and ExpectedCount ask for an apply, which isn't
// supported yet.
type RuleChange struct {
	Name               *string
	Enabled            *bool
	Conditions         *domain.RuleConditions
	CategoryID         *uuid.UUID
	ApplyRetroactively bool
	ExpectedCount      *int
}

// Rules manages a Household's Rules (rules-and-suggestions spec "Rules").
type Rules struct {
	scope      HouseholdScope
	accounts   Accounts
	categories LedgerCategories
	rules      RuleAggregate
	reader     RuleReader
}

// NewRules returns the Rules service.
func NewRules(scope HouseholdScope, accounts Accounts, categories LedgerCategories, rules RuleAggregate,
	reader RuleReader,
) *Rules {
	return &Rules{scope: scope, accounts: accounts, categories: categories, rules: rules, reader: reader}
}

// Create creates a Rule (consistency map: Create Rule). Its Category must
// be one of the Household's Income or Expense Categories, and its Account
// condition, if any, one of its Accounts.
func (r *Rules) Create(ctx context.Context, household uuid.UUID, req NewRule) (Rule, error) {
	if req.ApplyRetroactively || req.ExpectedCount != nil {
		return Rule{}, fmt.Errorf("create rule: %w", ErrApplyNotSupported)
	}

	id, err := sharedkernel.NewID()
	if err != nil {
		return Rule{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	var created Rule

	err = r.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		category, known, err := r.facts(ctx, tx, req.CategoryID, req.Conditions)
		if err != nil {
			return err
		}

		res, err := r.rules.Execute(ctx, tx, id, domain.CreateRule{
			Name: req.Name, Enabled: req.Enabled, Conditions: req.Conditions, Category: category, AccountKnown: known,
		})
		if err != nil {
			return err //nolint:wrapcheck // the Decider's refusal or the runtime's error
		}

		created = Rule{ID: id, RuleState: res.State}

		return nil
	})
	if err != nil {
		return Rule{}, fmt.Errorf("create rule: %w", err)
	}

	return created, nil
}

// Get returns the Rule; a deleted one is ErrRuleNotFound.
func (r *Rules) Get(ctx context.Context, household, id uuid.UUID) (Rule, error) {
	var got Rule

	err := r.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		var err error
		got, err = r.live(ctx, tx, id)

		return err
	})
	if err != nil {
		return Rule{}, fmt.Errorf("get rule %s: %w", id, err)
	}

	return got, nil
}

// List returns a page of the Household's Rules, by name.
func (r *Rules) List(ctx context.Context, household uuid.UUID, after *RuleCursor, limit int) (RulePage, error) {
	var page RulePage

	err := r.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		items, err := r.reader.Rules(ctx, tx, after, limit+1)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if len(items) > limit {
			items = items[:limit]
			last := items[len(items)-1]
			page.Next = &RuleCursor{NameKey: domain.Normalise(last.Name), ID: last.ID}
		}

		page.Items = items

		return nil
	})
	if err != nil {
		return RulePage{}, fmt.Errorf("list rules: %w", err)
	}

	return page, nil
}

// Change renames, enables or disables the Rule, or changes its conditions
// or Category, validated as a whole as Create validates them (consistency
// map: Change Rule). A change to its conditions or Category always applies
// the Rule to Accepted Transactions, which isn't supported yet: once
// validated, it is refused with ErrApplyNotSupported and nothing is
// recorded.
func (r *Rules) Change(ctx context.Context, household, id uuid.UUID, req RuleChange) (Rule, error) {
	if req.ApplyRetroactively || req.ExpectedCount != nil {
		return Rule{}, fmt.Errorf("change rule %s: %w", id, ErrApplyNotSupported)
	}

	var changed Rule

	err := r.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		before, err := r.live(ctx, tx, id)
		if err != nil {
			return err
		}

		conditions, category := before.Conditions, before.CategoryID
		if req.Conditions != nil {
			conditions = *req.Conditions
		}

		if req.CategoryID != nil {
			category = *req.CategoryID
		}

		facts, known, err := r.facts(ctx, tx, category, conditions)
		if err != nil {
			return err
		}

		res, err := r.rules.Execute(ctx, tx, id, domain.ChangeRule{
			Name: req.Name, Enabled: req.Enabled, Conditions: req.Conditions, Category: facts, AccountKnown: known,
		})
		if err != nil {
			return err //nolint:wrapcheck // the Decider's refusal or the runtime's error
		}

		// Refused once validated, so a refused definition says why first;
		// the transaction is rolled back.
		if res.State.CategoryID != before.CategoryID || !res.State.Conditions.Equal(before.Conditions) {
			return ErrApplyNotSupported
		}

		changed = Rule{ID: id, RuleState: res.State}

		return nil
	})
	if err != nil {
		return Rule{}, fmt.Errorf("change rule %s: %w", id, err)
	}

	return changed, nil
}

// Delete deletes the Rule. Accepted Transactions keep their Category and
// source (consistency map: Delete Rule).
func (r *Rules) Delete(ctx context.Context, household, id uuid.UUID) error {
	err := r.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		if _, err := r.live(ctx, tx, id); err != nil {
			return err
		}

		_, err := r.rules.Execute(ctx, tx, id, domain.DeleteRule{})

		return err //nolint:wrapcheck // the Decider's refusal or the runtime's error
	})
	if err != nil {
		return fmt.Errorf("delete rule %s: %w", id, err)
	}

	return nil
}

// live loads the Rule, or ErrRuleNotFound when it isn't the Household's or
// was deleted.
func (r *Rules) live(ctx context.Context, tx *eventstore.Tx, id uuid.UUID) (Rule, error) {
	fold, found, err := r.rules.Folds.Load(ctx, tx, id)
	if err != nil {
		return Rule{}, err //nolint:wrapcheck // the adapter's error
	}

	if !found || !fold.State.Live() {
		return Rule{}, ErrRuleNotFound
	}

	return Rule{ID: id, RuleState: fold.State}, nil
}

// facts looks up what the Rule Decider needs to know: the kind of the
// Category, refused with ErrCategoryNotFound when it isn't the Household's
// and ErrInternalCategory when it is Internal; and whether the Account
// condition, if there is one, names one of the Household's Accounts.
func (r *Rules) facts(ctx context.Context, tx *eventstore.Tx, category uuid.UUID, c domain.RuleConditions,
) (domain.RuleCategory, bool, error) {
	categories, err := r.categories.Categories(ctx, tx)
	if err != nil {
		return domain.RuleCategory{}, false, err //nolint:wrapcheck // the port's error
	}

	info, found := categories[category]

	switch {
	case !found:
		return domain.RuleCategory{}, false, ErrCategoryNotFound
	case info.Kind == domain.CategoryInternal:
		return domain.RuleCategory{}, false, ErrInternalCategory
	}

	known := false

	if c.AccountID != uuid.Nil {
		if known, err = r.accounts.AccountExists(ctx, tx, c.AccountID); err != nil {
			return domain.RuleCategory{}, false, err //nolint:wrapcheck // the port's error
		}
	}

	return domain.RuleCategory{ID: category, Kind: info.Kind}, known, nil
}

// String encodes the cursor for the API.
func (c RuleCursor) String() string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.ID.String() + "|" + c.NameKey))
}

// ParseRuleCursor decodes a cursor RuleCursor.String wrote.
func ParseRuleCursor(s string) (RuleCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return RuleCursor{}, ErrInvalidCursor
	}

	id, name, ok := strings.Cut(string(raw), "|")
	if !ok {
		return RuleCursor{}, ErrInvalidCursor
	}

	u, err := uuid.Parse(id)
	if err != nil {
		return RuleCursor{}, ErrInvalidCursor
	}

	return RuleCursor{NameKey: name, ID: u}, nil
}
