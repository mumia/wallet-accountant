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
	// Uncategorised returns the Household's Uncategorised Category.
	Uncategorised(ctx context.Context, tx *eventstore.Tx) (uuid.UUID, error)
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

// NewRule is the request to create a Rule. ApplyRetroactively also applies
// it to the Accepted Transactions it matches, which ExpectedCount, the
// count its preview gave, is then required for.
type NewRule struct {
	Name               string
	Enabled            bool
	Conditions         domain.RuleConditions
	CategoryID         uuid.UUID
	ApplyRetroactively bool
	ExpectedCount      *int
}

// RuleChange is the request to change a Rule: a nil field keeps its
// value. ApplyRetroactively, only with Enabled on a disabled Rule, also
// applies it to the Accepted Transactions it matches; a change to its
// conditions or Category always does. ExpectedCount, the count the preview
// gave, is required when it is applied, and only then.
type RuleChange struct {
	Name               *string
	Enabled            *bool
	Conditions         *domain.RuleConditions
	CategoryID         *uuid.UUID
	ApplyRetroactively bool
	ExpectedCount      *int
}

// RuleWritten is a Rule as a command left it, and the Rule application it
// recorded, if it applied the Rule to any Accepted Transaction.
type RuleWritten struct {
	Rule
	ApplicationID *uuid.UUID
}

// Rules manages a Household's Rules (rules-and-suggestions spec "Rules"),
// and applies them to Accepted Transactions ("Retroactive apply").
type Rules struct {
	scope      HouseholdScope
	accounts   Accounts
	categories LedgerCategories
	rules      RuleAggregate
	reader     RuleReader
	applier    applier
}

// NewRules returns the Rules service. Applying a Rule recategorises
// Imported transactions' Ledger Transactions and records a Rule
// application.
func NewRules(scope HouseholdScope, accounts Accounts, ledger Ledger, categories LedgerCategories, rules RuleAggregate,
	reader RuleReader, rows ImportedTransactionAggregate, imported ImportedTransactionReader,
	applications RuleApplicationAggregate,
) *Rules {
	return &Rules{
		scope: scope, accounts: accounts, categories: categories, rules: rules, reader: reader,
		applier: applier{
			ledger: ledger, categories: categories, rows: rows, reader: imported, rules: reader,
			applications: applications,
		},
	}
}

// Create creates a Rule (consistency map: Create Rule). Its Category must
// be one of the Household's Income or Expense Categories, and its Account
// condition, if any, one of its Accounts. With ApplyRetroactively, it is
// then applied to the Accepted Transactions it matches in the same
// transaction, if they are ExpectedCount; otherwise it is refused with a
// *RulePreviewStaleError and nothing is recorded.
func (r *Rules) Create(ctx context.Context, household uuid.UUID, req NewRule) (RuleWritten, error) {
	if err := expectedCount(req.ApplyRetroactively, req.ExpectedCount); err != nil {
		return RuleWritten{}, fmt.Errorf("create rule: %w", err)
	}

	id, err := sharedkernel.NewID()
	if err != nil {
		return RuleWritten{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	application, err := sharedkernel.NewID()
	if err != nil {
		return RuleWritten{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	var created RuleWritten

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

		created = RuleWritten{Rule: Rule{ID: id, RuleState: res.State}}

		if req.ApplyRetroactively {
			created.ApplicationID, err = r.applier.apply(ctx, tx, application, id, domain.RuleDefinition{
				Conditions: res.State.Conditions, CategoryID: category.ID, CategoryKind: category.Kind,
			}, *req.ExpectedCount)
		}

		return err
	})
	if err != nil {
		return RuleWritten{}, fmt.Errorf("create rule: %w", err)
	}

	return created, nil
}

// expectedCount checks the expected count goes with an apply, and only
// with one.
func expectedCount(apply bool, expected *int) error {
	switch {
	case apply && expected == nil:
		return ErrExpectedCountRequired
	case !apply && expected != nil:
		return ErrExpectedCountWithoutApply
	default:
		return nil
	}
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
// the Rule to Accepted Transactions, and enabling a disabled Rule does with
// ApplyRetroactively, in the same transaction, as Create does. A rename,
// enable or disable alone applies nothing.
func (r *Rules) Change(ctx context.Context, household, id uuid.UUID, req RuleChange) (RuleWritten, error) {
	application, err := sharedkernel.NewID()
	if err != nil {
		return RuleWritten{}, err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	var changed RuleWritten

	err = r.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		before, err := r.live(ctx, tx, id)
		if err != nil {
			return err
		}

		enabling := req.Enabled != nil && *req.Enabled && !before.Enabled
		if req.ApplyRetroactively && !enabling {
			return ErrApplyWithoutEnabling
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

		// Checked once validated, so a refused definition says why first.
		apply := req.ApplyRetroactively || res.State.CategoryID != before.CategoryID ||
			!res.State.Conditions.Equal(before.Conditions)
		if err := expectedCount(apply, req.ExpectedCount); err != nil {
			return err
		}

		changed = RuleWritten{Rule: Rule{ID: id, RuleState: res.State}}

		if apply {
			changed.ApplicationID, err = r.applier.apply(ctx, tx, application, id, domain.RuleDefinition{
				Conditions: res.State.Conditions, CategoryID: facts.ID, CategoryKind: facts.Kind,
			}, *req.ExpectedCount)
		}

		return err
	})
	if err != nil {
		return RuleWritten{}, fmt.Errorf("change rule %s: %w", id, err)
	}

	return changed, nil
}

// Preview works out every Accepted Transaction a Rule with the definition
// would recategorise, without recording anything (consistency map: Preview
// Rule): how many, and a page of them, latest Booking date first. The
// definition is validated as Create validates it. RuleID names the Rule
// being changed or enabled, which isn't listed among the overlapping Rules;
// it must be one of the Household's live Rules.
func (r *Rules) Preview(ctx context.Context, household uuid.UUID, req RulePreviewRequest, after *ImportedCursor,
	limit int,
) (RulePreview, error) {
	var out RulePreview

	err := r.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		self := uuid.Nil

		if req.RuleID != nil {
			if _, err := r.live(ctx, tx, *req.RuleID); err != nil {
				return err
			}

			self = *req.RuleID
		}

		category, known, err := r.facts(ctx, tx, req.CategoryID, req.Conditions)
		if err != nil {
			return err
		}

		conditions, err := domain.ValidRuleDefinition(req.Conditions, category, known)
		if err != nil {
			return err //nolint:wrapcheck // the domain's refusal
		}

		set, _, err := r.applier.recategorisations(ctx, tx, domain.RuleDefinition{
			Conditions: conditions, CategoryID: category.ID, CategoryKind: category.Kind,
		}, self)
		if err != nil {
			return err
		}

		uncategorised, err := r.categories.Uncategorised(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the port's error
		}

		out = previewPage(set, after, limit, category.ID, uncategorised)

		return nil
	})
	if err != nil {
		return RulePreview{}, fmt.Errorf("preview rule: %w", err)
	}

	return out, nil
}

// previewPage is the page of the set, latest first, just after the cursor.
func previewPage(set []domain.Recategorisation, after *ImportedCursor, limit int, category, uncategorised uuid.UUID,
) RulePreview {
	out := RulePreview{Count: len(set), Items: []PreviewItem{}}

	start := 0

	if after != nil {
		start = len(set)

		for n, r := range set {
			d := r.Row.State.BookingDate
			if d.Before(after.BookingDate) || (d.Equal(after.BookingDate) && compareIDs(r.Row.ID, after.ID) < 0) {
				start = n

				break
			}
		}
	}

	end := min(start+limit, len(set))

	for _, r := range set[start:end] {
		current := r.Row.State.CategoryID
		if current == uuid.Nil {
			current = uncategorised
		}

		out.Items = append(out.Items, PreviewItem{
			ImportedTransactionID: r.Row.ID, Row: r.Row.State, CurrentCategoryID: current, NewCategoryID: category,
			OverlappingRuleIDs: r.OverlappingRuleIDs,
		})
	}

	if end < len(set) {
		last := set[end-1].Row
		out.Next = &ImportedCursor{BookingDate: last.State.BookingDate, ID: last.ID}
	}

	return out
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
