package app

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// Stream type and event types of the Rule application aggregate
// (ADR-0015).
const (
	RuleApplicationStreamType = "ingestion.rule_application"
	RuleAppliedType           = "io.walletaccountant.ingestion.rule_application.applied.v1"
	RuleApplicationUndoneType = "io.walletaccountant.ingestion.rule_application.undone.v1"
)

var (
	// ErrRulePreviewStale is returned, as a *RulePreviewStaleError, for an
	// apply whose expected count isn't how many Transactions it changes
	// now: nothing is recorded.
	ErrRulePreviewStale = errors.New("rule preview stale")
	// ErrExpectedCountRequired is returned for a Rule command that applies
	// the Rule without the count its preview gave.
	ErrExpectedCountRequired = errors.New("expected_count is required when the rule is applied")
	// ErrExpectedCountWithoutApply is returned for a Rule command with an
	// expected count that doesn't apply the Rule, such as a rename.
	ErrExpectedCountWithoutApply = errors.New("expected_count only goes with a command that applies the rule")
	// ErrApplyWithoutEnabling is returned for a change asking to apply the
	// Rule that doesn't enable a disabled one.
	ErrApplyWithoutEnabling = errors.New("apply_retroactively only goes with enabling a disabled rule")
	// ErrRuleApplicationNotFound is returned for a Rule application that
	// isn't the Household's.
	ErrRuleApplicationNotFound = errors.New("rule application not found")
	// ErrRuleApplicationUndone is returned for undoing a Rule application
	// again.
	ErrRuleApplicationUndone = domain.ErrRuleApplicationUndone
)

// RulePreviewStaleError is an apply refused because the preview it was
// made from is out of date: Expected is the count the request gave, Count
// how many Transactions it changes now.
type RulePreviewStaleError struct {
	Expected int
	Count    int
}

func (e *RulePreviewStaleError) Error() string {
	return fmt.Sprintf("%s: expected %d, now %d", ErrRulePreviewStale, e.Expected, e.Count)
}

func (e *RulePreviewStaleError) Unwrap() error { return ErrRulePreviewStale }

// RuleApplicationAggregate is the Rule application Decider wired to the
// runtime.
type RuleApplicationAggregate = eventstore.Aggregate[domain.RuleApplicationState, domain.RuleApplicationCommand,
	domain.RuleApplicationEvent]

// NewRuleApplicationAggregate wires the Rule application Decider to its fold
// store.
func NewRuleApplicationAggregate(folds eventstore.FoldStore[domain.RuleApplicationState]) RuleApplicationAggregate {
	codec := eventstore.NewCodec[domain.RuleApplicationEvent](Source)
	eventstore.Register[domain.RuleApplicationEvent, domain.RuleApplied](codec, RuleAppliedType)
	eventstore.Register[domain.RuleApplicationEvent, domain.RuleApplicationUndone](codec, RuleApplicationUndoneType)

	return RuleApplicationAggregate{
		StreamType:        RuleApplicationStreamType,
		Decider:           domain.RuleApplication,
		Codec:             codec,
		Folds:             folds,
		FoldSchemaVersion: 1,
	}
}

// RuleApplication is a Rule application as the API lists it: Count is how
// many Transactions it recategorised. UndoneAt and UndoneBy are zero until
// it is undone.
type RuleApplication struct {
	ID        uuid.UUID
	RuleID    uuid.UUID
	AppliedAt time.Time
	AppliedBy uuid.UUID
	Count     int
	Undone    bool
	UndoneAt  time.Time
	UndoneBy  uuid.UUID
}

// RuleApplicationItem is one row of a Rule application, at Position in the
// order it was recorded, and what became of it.
type RuleApplicationItem struct {
	Position int
	domain.RuleApplicationItem
	Outcome domain.RuleApplicationOutcome
}

// RuleApplicationCursor is where a page of Rule applications starts: just
// after this one, newest first.
type RuleApplicationCursor struct {
	AppliedAt time.Time
	ID        uuid.UUID
}

// RuleApplicationReader reads the Household's Rule applications.
type RuleApplicationReader interface {
	// RuleApplications returns up to limit of the Household's Rule
	// applications, of the Rule when rule isn't nil, after the cursor (nil:
	// from the first), newest first, then by ID.
	RuleApplications(ctx context.Context, tx *eventstore.Tx, rule *uuid.UUID, after *RuleApplicationCursor,
		limit int) ([]RuleApplication, error)
	// RuleApplicationItems returns up to limit rows of the Rule
	// application, after the position (nil: from the first), in order.
	RuleApplicationItems(ctx context.Context, tx *eventstore.Tx, id uuid.UUID, after *int, limit int,
	) ([]RuleApplicationItem, error)
}

// RulePreviewRequest is a Rule definition to preview: RuleID names the Rule
// being changed or enabled, nil for a new one.
type RulePreviewRequest struct {
	RuleID     *uuid.UUID
	Conditions domain.RuleConditions
	CategoryID uuid.UUID
}

// PreviewItem is a Transaction an apply would recategorise: its row, its
// current Category (Uncategorised's ID when it has none) and the Category
// it would get, and the other enabled Rules that also match it.
type PreviewItem struct {
	ImportedTransactionID uuid.UUID
	Row                   domain.ImportedTransactionState
	CurrentCategoryID     uuid.UUID
	NewCategoryID         uuid.UUID
	OverlappingRuleIDs    []uuid.UUID
}

// RulePreview is how many Transactions an apply would recategorise, and a
// page of them, latest Booking date first; Next is nil on the last page.
type RulePreview struct {
	Count int
	Items []PreviewItem
	Next  *ImportedCursor
}

// UndoneRuleApplication is a Rule application as its undo left it, with how
// many rows the undo restored and skipped.
type UndoneRuleApplication struct {
	Application RuleApplication
	Restored    int
	Skipped     int
}

// applier works out and applies the Transactions a Rule recategorises, and
// undoes it (rules-and-suggestions spec "Retroactive apply"). Rules and
// RuleApplications share it.
type applier struct {
	ledger       Ledger
	categories   LedgerCategories
	rows         ImportedTransactionAggregate
	reader       ImportedTransactionReader
	rules        RuleReader
	applications RuleApplicationAggregate
}

// recategorisations is every Accepted Transaction the definition
// recategorises (domain.Recategorisations) for the Rule self (uuid.Nil for
// a new one), with the versions of their folds as read.
func (a applier) recategorisations(ctx context.Context, tx *eventstore.Tx, d domain.RuleDefinition, self uuid.UUID,
) ([]domain.Recategorisation, map[uuid.UUID]int64, error) {
	candidates, err := a.reader.ApplyCandidates(ctx, tx)
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // the adapter's error
	}

	rules, err := enabledRules(ctx, tx, a.rules, a.categories)
	if err != nil {
		return nil, nil, err
	}

	rows := make([]domain.RowOf, 0, len(candidates))
	versions := make(map[uuid.UUID]int64, len(candidates))

	for _, c := range candidates {
		rows = append(rows, domain.RowOf{ID: c.ID, State: c.State})
		versions[c.ID] = c.Version
	}

	return domain.Recategorisations(d, self, rows, rules), versions, nil
}

// apply applies the Rule's definition d to the Accepted Transactions it
// recategorises, in the caller's transaction, once they are as many as
// expected, and records the Rule application id. It returns nil when there
// were none: no Rule application is recorded then. The rows' folds are
// locked in ID order and must be as they were read, or the whole command is
// retried; the Ledger then recategorises their Transactions in ID order,
// and the rows record a Rule source naming the Rule, in ID order.
func (a applier) apply(ctx context.Context, tx *eventstore.Tx, id, rule uuid.UUID, d domain.RuleDefinition,
	expected int,
) (*uuid.UUID, error) {
	set, versions, err := a.recategorisations(ctx, tx, d, rule)
	if err != nil {
		return nil, err
	}

	if len(set) != expected {
		return nil, &RulePreviewStaleError{Expected: expected, Count: len(set)}
	}

	if len(set) == 0 {
		return nil, nil //nolint:nilnil // no Rule application recorded
	}

	byID := slices.Clone(set)
	slices.SortFunc(byID, func(x, y domain.Recategorisation) int { return compareIDs(x.Row.ID, y.Row.ID) })

	if err := a.lock(ctx, tx, byID, versions); err != nil {
		return nil, err
	}

	byTransaction := slices.Clone(set)
	slices.SortFunc(byTransaction, func(x, y domain.Recategorisation) int {
		return compareIDs(x.Row.State.TransactionID, y.Row.State.TransactionID)
	})

	for _, r := range byTransaction {
		if err := a.ledger.Recategorise(ctx, tx, r.Row.State.TransactionID, d.CategoryID); err != nil {
			return nil, err //nolint:wrapcheck // the port's error
		}
	}

	items := make([]domain.RuleApplicationItem, 0, len(byID))
	source := domain.CategorySource{Kind: domain.SourceRule, RuleIDs: []sharedkernel.ID{rule}}

	for _, r := range byID {
		s := r.Row.State

		if _, err := a.rows.Execute(ctx, tx, r.Row.ID, domain.CategoriseImportedTransaction{
			TransactionID: s.TransactionID, CategoryID: d.CategoryID, Source: source,
		}); err != nil {
			return nil, fmt.Errorf("apply rule to imported transaction %s: %w", r.Row.ID, err)
		}

		items = append(items, domain.RuleApplicationItem{
			ImportedTransactionID: r.Row.ID, TransactionID: s.TransactionID, PreviousCategoryID: s.CategoryID,
			PreviousSource: s.Source.Kind, PreviousRuleIDs: s.Source.RuleIDs, AppliedCategoryID: d.CategoryID,
		})
	}

	if _, err := a.applications.Execute(ctx, tx, id, domain.RecordRuleApplication{RuleID: rule, Items: items}); err != nil {
		return nil, fmt.Errorf("record rule application: %w", err)
	}

	return &id, nil
}

// lock locks the rows' folds in ID order and checks each is still at the
// version it was read at: one that moved on was changed by a command that
// committed meanwhile, and the whole command is retried.
func (a applier) lock(ctx context.Context, tx *eventstore.Tx, byID []domain.Recategorisation,
	versions map[uuid.UUID]int64,
) error {
	ids := make([]uuid.UUID, 0, len(byID))
	for _, r := range byID {
		ids = append(ids, r.Row.ID)
	}

	locked, err := a.reader.LockImported(ctx, tx, ids)
	if err != nil {
		return err //nolint:wrapcheck // the adapter's error
	}

	for _, id := range ids {
		if locked[id] != versions[id] {
			return fmt.Errorf("%w: imported transaction %s changed while the rule was applied",
				eventstore.ErrVersionConflict, id)
		}
	}

	return nil
}

// enabledRules are the Household's enabled Rules with their Categories'
// kinds and names.
func enabledRules(ctx context.Context, tx *eventstore.Tx, reader RuleReader, categories LedgerCategories,
) ([]domain.SuggestingRule, error) {
	enabled, err := reader.EnabledRules(ctx, tx)
	if err != nil || len(enabled) == 0 {
		return nil, err //nolint:wrapcheck // the adapter's error
	}

	known, err := categories.Categories(ctx, tx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the port's error
	}

	out := make([]domain.SuggestingRule, 0, len(enabled))

	for _, r := range enabled {
		c := known[r.CategoryID]
		out = append(out, domain.SuggestingRule{
			ID: r.ID, Conditions: r.Conditions, CategoryID: r.CategoryID, CategoryKind: c.Kind, CategoryName: c.Name,
		})
	}

	return out, nil
}

func compareIDs(a, b uuid.UUID) int { return cmp.Compare(a.String(), b.String()) }

// RuleApplications lists a Household's Rule applications and undoes them.
type RuleApplications struct {
	scope   HouseholdScope
	applier applier
	reader  RuleApplicationReader
}

// NewRuleApplications returns the RuleApplications service.
func NewRuleApplications(scope HouseholdScope, ledger Ledger, categories LedgerCategories,
	rows ImportedTransactionAggregate, imported ImportedTransactionReader, rules RuleReader,
	applications RuleApplicationAggregate, reader RuleApplicationReader,
) *RuleApplications {
	return &RuleApplications{
		scope: scope,
		applier: applier{
			ledger: ledger, categories: categories, rows: rows, reader: imported, rules: rules, applications: applications,
		},
		reader: reader,
	}
}

// List returns a page of the Household's Rule applications, of the Rule
// when rule isn't nil, newest first.
func (s *RuleApplications) List(ctx context.Context, household uuid.UUID, rule *uuid.UUID,
	after *RuleApplicationCursor, limit int,
) ([]RuleApplication, *RuleApplicationCursor, error) {
	var (
		items []RuleApplication
		next  *RuleApplicationCursor
	)

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		var err error

		items, err = s.reader.RuleApplications(ctx, tx, rule, after, limit+1)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if len(items) > limit {
			items = items[:limit]
			last := items[len(items)-1]
			next = &RuleApplicationCursor{AppliedAt: last.AppliedAt, ID: last.ID}
		}

		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list rule applications: %w", err)
	}

	return items, next, nil
}

// Items returns a page of the Rule application's rows, in the order it
// recorded them, after the position (nil: from the first). A previous
// Category of Uncategorised is given as the Household's Uncategorised
// Category.
func (s *RuleApplications) Items(ctx context.Context, household, id uuid.UUID, after *int, limit int,
) ([]RuleApplicationItem, *int, error) {
	var (
		items []RuleApplicationItem
		next  *int
	)

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		_, found, err := s.applier.applications.Folds.Load(ctx, tx, id)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if !found {
			return ErrRuleApplicationNotFound
		}

		if items, err = s.reader.RuleApplicationItems(ctx, tx, id, after, limit+1); err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if len(items) > limit {
			items = items[:limit]
			next = new(items[len(items)-1].Position)
		}

		uncategorised, err := s.applier.categories.Uncategorised(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the port's error
		}

		for n := range items {
			if items[n].PreviousCategoryID == uuid.Nil {
				items[n].PreviousCategoryID = uncategorised
			}
		}

		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list rule application %s items: %w", id, err)
	}

	return items, next, nil
}

// Undo undoes the Rule application once, in one transaction, even after
// its Rule was changed or deleted (rules-and-suggestions spec "Undo";
// consistency map: Undo Rule application). Its rows' folds are locked in ID
// order and each gets its domain.UndoOutcome: a restored row gets its
// previous Category back through the Ledger, Transactions in ID order, and
// its previous source, rows in ID order. A row whose previous Category is
// no longer the Household's is skipped as changed. The Rule's definition
// isn't touched.
func (s *RuleApplications) Undo(ctx context.Context, household, id uuid.UUID) (UndoneRuleApplication, error) {
	var out UndoneRuleApplication

	err := s.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		fold, found, err := s.applier.applications.Folds.Load(ctx, tx, id)

		switch {
		case err != nil:
			return err //nolint:wrapcheck // the adapter's error
		case !found:
			return ErrRuleApplicationNotFound
		case fold.State.Undone:
			return ErrRuleApplicationUndone
		}

		outcomes, err := s.outcomes(ctx, tx, fold.State)
		if err != nil {
			return err
		}

		if err := s.restore(ctx, tx, fold.State.Items, outcomes); err != nil {
			return err
		}

		res, err := s.applier.applications.Execute(ctx, tx, id, domain.UndoRuleApplication{Outcomes: outcomes})
		if err != nil {
			return err //nolint:wrapcheck // the Decider's refusal or the runtime's error
		}

		out = UndoneRuleApplication{
			Application: applicationOf(id, res.State), Restored: res.State.Restored(), Skipped: res.State.Skipped(),
		}

		return nil
	})
	if err != nil {
		return UndoneRuleApplication{}, fmt.Errorf("undo rule application %s: %w", id, err)
	}

	return out, nil
}

// outcomes locks the rows' folds in ID order and works out what the undo
// does with each, in the Rule application's order.
func (s *RuleApplications) outcomes(ctx context.Context, tx *eventstore.Tx, a domain.RuleApplicationState,
) ([]domain.ItemOutcome, error) {
	ids := make([]uuid.UUID, 0, len(a.Items))
	for _, i := range a.Items {
		ids = append(ids, i.ImportedTransactionID)
	}

	slices.SortFunc(ids, compareIDs)

	if _, err := s.applier.reader.LockImported(ctx, tx, ids); err != nil {
		return nil, err //nolint:wrapcheck // the adapter's error
	}

	categories, err := s.applier.categories.Categories(ctx, tx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the port's error
	}

	openMonths := map[uuid.UUID]string{}
	outcomes := make([]domain.ItemOutcome, 0, len(a.Items))

	for _, item := range a.Items {
		row, found, err := s.applier.rows.Folds.Load(ctx, tx, item.ImportedTransactionID)
		if err != nil {
			return nil, err //nolint:wrapcheck // the adapter's error
		}

		var openMonth string

		if item.PreviousCategoryID == uuid.Nil && found {
			if openMonth, err = s.openMonth(ctx, tx, openMonths, row.State.AccountID); err != nil {
				return nil, err
			}
		}

		outcome := domain.OutcomeSkippedReversed
		if found {
			outcome = domain.UndoOutcome(item, a.RuleID, row.State, openMonth)
		}

		if _, known := categories[item.PreviousCategoryID]; outcome == domain.OutcomeRestored &&
			item.PreviousCategoryID != uuid.Nil && !known {
			outcome = domain.OutcomeSkippedChanged
		}

		outcomes = append(outcomes, domain.ItemOutcome{ImportedTransactionID: item.ImportedTransactionID, Outcome: outcome})
	}

	return outcomes, nil
}

// openMonth is the Account's Open month, read once with its fold locked FOR
// SHARE so it can't close before the undo commits.
func (s *RuleApplications) openMonth(ctx context.Context, tx *eventstore.Tx, known map[uuid.UUID]string,
	account uuid.UUID,
) (string, error) {
	if m, ok := known[account]; ok {
		return m, nil
	}

	months, err := s.applier.ledger.AccountMonthsForShare(ctx, tx, account)
	if err != nil {
		return "", err //nolint:wrapcheck // the port's error
	}

	known[account] = months.OpenMonth

	return months.OpenMonth, nil
}

// restore gives every restored row its previous Category back through the
// Ledger, Transactions in ID order, and then its previous source, rows in
// ID order.
func (s *RuleApplications) restore(ctx context.Context, tx *eventstore.Tx, items []domain.RuleApplicationItem,
	outcomes []domain.ItemOutcome,
) error {
	restored := make([]domain.RuleApplicationItem, 0, len(items))

	for n, i := range items {
		if outcomes[n].Outcome == domain.OutcomeRestored {
			restored = append(restored, i)
		}
	}

	slices.SortFunc(restored, func(x, y domain.RuleApplicationItem) int {
		return compareIDs(x.TransactionID, y.TransactionID)
	})

	for _, i := range restored {
		if err := s.applier.ledger.Recategorise(ctx, tx, i.TransactionID, i.PreviousCategoryID); err != nil {
			return err //nolint:wrapcheck // the port's error
		}
	}

	slices.SortFunc(restored, func(x, y domain.RuleApplicationItem) int {
		return compareIDs(x.ImportedTransactionID, y.ImportedTransactionID)
	})

	for _, i := range restored {
		if _, err := s.applier.rows.Execute(ctx, tx, i.ImportedTransactionID, domain.CategoriseImportedTransaction{
			TransactionID: i.TransactionID, CategoryID: i.PreviousCategoryID, Source: i.PreviousCategorySource(),
		}); err != nil {
			return fmt.Errorf("restore imported transaction %s: %w", i.ImportedTransactionID, err)
		}
	}

	return nil
}

func applicationOf(id uuid.UUID, s domain.RuleApplicationState) RuleApplication {
	return RuleApplication{
		ID: id, RuleID: s.RuleID, AppliedAt: s.AppliedAt, AppliedBy: s.AppliedBy, Count: len(s.Items),
		Undone: s.Undone, UndoneAt: s.UndoneAt, UndoneBy: s.UndoneBy,
	}
}

// String encodes the cursor for the API.
func (c RuleApplicationCursor) String() string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.AppliedAt.UTC().Format(time.RFC3339Nano) + "|" + c.ID.String()))
}

// ParseRuleApplicationCursor decodes a cursor RuleApplicationCursor.String
// wrote.
func ParseRuleApplicationCursor(s string) (RuleApplicationCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return RuleApplicationCursor{}, ErrInvalidCursor
	}

	at, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return RuleApplicationCursor{}, ErrInvalidCursor
	}

	t, errAt := time.Parse(time.RFC3339Nano, at)
	u, errID := uuid.Parse(id)

	if errAt != nil || errID != nil {
		return RuleApplicationCursor{}, ErrInvalidCursor
	}

	return RuleApplicationCursor{AppliedAt: t, ID: u}, nil
}

// PositionCursor encodes a position in a Rule application's rows as a
// cursor.
func PositionCursor(position int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(position)))
}

// ParsePositionCursor decodes a cursor PositionCursor wrote.
func ParsePositionCursor(s string) (int, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return 0, ErrInvalidCursor
	}

	n, err := strconv.Atoi(string(raw))
	if err != nil || n < 0 {
		return 0, ErrInvalidCursor
	}

	return n, nil
}
