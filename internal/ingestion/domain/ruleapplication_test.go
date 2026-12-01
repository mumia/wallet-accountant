package domain_test

import (
	"slices"
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

var (
	household2 = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000040")
	thirdRule  = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000041")
	row1       = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000051")
	row2       = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000052")
	row3       = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000053")
	tx1        = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000061")
	tx2        = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000062")
)

func on(date string) time.Time {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		panic(err)
	}

	return d
}

// ruleRowOf is an Accepted row on checking at Mercadona, in category with
// source.
func ruleRowOf(id sharedkernel.ID, date, amount string, category sharedkernel.ID, source domain.SourceKind,
) domain.RowOf {
	s := ruleRow("MERCADONA", "COMPRA MERCADONA", amount)
	s.State, s.TransactionID, s.BookingDate = domain.ImportedAccepted, tx1, on(date)
	s.CategoryID, s.Source = category, domain.CategorySource{Kind: source}

	return domain.RowOf{ID: id, State: s}
}

func ids(items []domain.Recategorisation) []sharedkernel.ID {
	out := make([]sharedkernel.ID, 0, len(items))
	for _, i := range items {
		out = append(out, i.Row.ID)
	}

	return out
}

// A retroactive apply touches every Accepted, non-Manual row that isn't a
// Transfer leg, that the definition matches and fits, and whose Category
// differs, closed months included; latest first (rules-and-suggestions spec
// "Retroactive apply").
func TestRecategorisations(t *testing.T) {
	t.Parallel()

	def := domain.RuleDefinition{
		Conditions:   domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona")},
		CategoryID:   groceries,
		CategoryKind: domain.CategoryExpense,
	}

	learned := ruleRowOf(row1, "2026-09-03", "-10.00", household2, domain.SourceLearned)
	uncategorised := ruleRowOf(row2, "2026-11-01", "-12.00", sharedkernel.NilID, "")
	ruled := ruleRowOf(row3, "2026-11-01", "-14.00", household2, domain.SourceRule)

	manual := ruleRowOf(sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000054"), "2026-11-02", "-1.00",
		household2, domain.SourceManual)
	already := ruleRowOf(sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000055"), "2026-11-02", "-1.00",
		groceries, domain.SourceLearned)
	refund := ruleRowOf(sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000056"), "2026-11-02", "3.00",
		household2, domain.SourceLearned)
	leg := ruleRowOf(sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000057"), "2026-11-02", "-1.00",
		sharedkernel.NilID, "")
	leg.State.TransferLeg = true
	pending := ruleRowOf(sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000058"), "2026-11-02", "-1.00",
		sharedkernel.NilID, "")
	pending.State.State = domain.ImportedPending
	elsewhere := ruleRowOf(sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000059"), "2026-11-02", "-1.00",
		household2, domain.SourceLearned)
	elsewhere.State.Party = "LIDL"

	rows := []domain.RowOf{learned, manual, uncategorised, already, refund, leg, pending, elsewhere, ruled}

	got := domain.Recategorisations(def, aRule, rows, nil)
	if want := []sharedkernel.ID{row3, row2, row1}; !slices.Equal(ids(got), want) {
		t.Errorf("recategorised %v, want %v (latest first, then by ID, latest first)", ids(got), want)
	}

	if got := domain.Recategorisations(def, aRule, nil, nil); got == nil || len(got) != 0 {
		t.Errorf("no rows: %v, want an empty list", got)
	}
}

// Each recategorised row names the other enabled Rules that match and fit
// it; the Rule being applied isn't one.
func TestRecategorisationsOverlap(t *testing.T) {
	t.Parallel()

	contains := domain.RuleConditions{Party: text(domain.OperatorContains, "mercadona")}
	def := domain.RuleDefinition{Conditions: contains, CategoryID: groceries, CategoryKind: domain.CategoryExpense}

	rules := []domain.SuggestingRule{
		{ID: thirdRule, Conditions: contains, CategoryID: household2, CategoryKind: domain.CategoryExpense},
		{ID: aRule, Conditions: contains, CategoryID: groceries, CategoryKind: domain.CategoryExpense},
		{ID: otherRule, Conditions: contains, CategoryID: salary, CategoryKind: domain.CategoryIncome},
	}

	got := domain.Recategorisations(def, aRule, []domain.RowOf{
		ruleRowOf(row1, "2026-11-01", "-10.00", household2, domain.SourceRule),
	}, rules)

	if len(got) != 1 || !slices.Equal(got[0].OverlappingRuleIDs, []sharedkernel.ID{thirdRule}) {
		t.Errorf("overlapping = %+v, want only %s (aRule is the one applied, otherRule's Income doesn't fit)",
			got, thirdRule)
	}
}

func appliedItem() domain.RuleApplicationItem {
	return domain.RuleApplicationItem{
		ImportedTransactionID: row1, TransactionID: tx1, PreviousCategoryID: household2,
		PreviousSource: domain.SourceLearned, AppliedCategoryID: groceries,
	}
}

// What undo does with each row depends on what happened to it since
// (rules-and-suggestions spec "Undo").
func TestUndoOutcome(t *testing.T) {
	t.Parallel()

	now := func(change func(*domain.ImportedTransactionState)) domain.ImportedTransactionState {
		s := ruleRowOf(row1, "2026-10-05", "-10.00", groceries, domain.SourceRule).State
		s.Source.RuleIDs = []sharedkernel.ID{aRule}
		change(&s)

		return s
	}
	fromUncategorised := appliedItem()
	fromUncategorised.PreviousCategoryID, fromUncategorised.PreviousSource = sharedkernel.NilID, ""

	for _, c := range []struct {
		name string
		item domain.RuleApplicationItem
		row  domain.ImportedTransactionState
		want domain.RuleApplicationOutcome
	}{
		{"untouched", appliedItem(), now(func(s *domain.ImportedTransactionState) {
			s.BookingDate = on("2026-11-05")
		}), domain.OutcomeRestored},
		{
			"untouched, in a closed month", appliedItem(), now(func(*domain.ImportedTransactionState) {}),
			domain.OutcomeRestored,
		},
		{"returned to pending", appliedItem(), now(func(s *domain.ImportedTransactionState) {
			s.State, s.TransactionID = domain.ImportedPending, sharedkernel.NilID
		}), domain.OutcomeSkippedReversed},
		{"Accepted again by another Transaction", appliedItem(), now(func(s *domain.ImportedTransactionState) {
			s.TransactionID = tx2
		}), domain.OutcomeSkippedReversed},
		{"recategorised by hand", appliedItem(), now(func(s *domain.ImportedTransactionState) {
			s.CategoryID, s.Source = household2, domain.CategorySource{Kind: domain.SourceManual}
		}), domain.OutcomeSkippedChanged},
		{"same Category set by hand", appliedItem(), now(func(s *domain.ImportedTransactionState) {
			s.Source = domain.CategorySource{Kind: domain.SourceManual}
		}), domain.OutcomeSkippedChanged},
		{"applied again by another Rule", appliedItem(), now(func(s *domain.ImportedTransactionState) {
			s.Source.RuleIDs = []sharedkernel.ID{otherRule}
		}), domain.OutcomeSkippedChanged},
		{
			"back to Uncategorised in a closed month", fromUncategorised, now(func(*domain.ImportedTransactionState) {}),
			domain.OutcomeSkippedClosedMonth,
		},
		{"back to Uncategorised in the Open month", fromUncategorised, now(func(s *domain.ImportedTransactionState) {
			s.BookingDate = on("2026-11-05")
		}), domain.OutcomeRestored},
	} {
		if got := domain.UndoOutcome(c.item, aRule, c.row, "2026-11"); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// A Rule application records what it recategorised, once, and is undone
// once, with an outcome for every row.
func TestRuleApplicationDecider(t *testing.T) {
	t.Parallel()

	items := []domain.RuleApplicationItem{appliedItem()}
	var applied domain.RuleApplicationEvent = domain.RuleApplied{RuleID: aRule, Items: items}

	decidertest.Given(t, domain.RuleApplication).
		When(domain.RecordRuleApplication{RuleID: aRule, Items: items}).
		Then(applied)

	decidertest.Given(t, domain.RuleApplication, applied).
		When(domain.RecordRuleApplication{RuleID: aRule, Items: items}).
		ThenError(domain.ErrRuleApplicationAlreadyRecorded)

	decidertest.Given(t, domain.RuleApplication).
		When(domain.RecordRuleApplication{RuleID: aRule}).
		ThenError(domain.ErrRuleApplicationEmpty)

	decidertest.Given(t, domain.RuleApplication).
		When(domain.RecordRuleApplication{Items: items}).
		ThenError(domain.ErrRuleApplicationRuleRequired)

	s := decidertest.Given(t, domain.RuleApplication, applied).State()
	if !s.Recorded || s.RuleID != aRule || !slices.Equal(s.Outcomes, []domain.RuleApplicationOutcome{domain.OutcomeApplied}) {
		t.Errorf("state = %+v, want recorded for %s with every row APPLIED", s, aRule)
	}

	restored := []domain.ItemOutcome{{ImportedTransactionID: row1, Outcome: domain.OutcomeRestored}}
	var undone domain.RuleApplicationEvent = domain.RuleApplicationUndone{Outcomes: restored}

	decidertest.Given(t, domain.RuleApplication, applied).
		When(domain.UndoRuleApplication{Outcomes: restored}).
		Then(undone)

	decidertest.Given(t, domain.RuleApplication, applied, undone).
		When(domain.UndoRuleApplication{Outcomes: restored}).
		ThenError(domain.ErrRuleApplicationUndone)

	decidertest.Given(t, domain.RuleApplication).
		When(domain.UndoRuleApplication{Outcomes: restored}).
		ThenError(domain.ErrRuleApplicationNotRecorded)

	for name, outcomes := range map[string][]domain.ItemOutcome{
		"none":          nil,
		"another row":   {{ImportedTransactionID: row2, Outcome: domain.OutcomeRestored}},
		"still APPLIED": {{ImportedTransactionID: row1, Outcome: domain.OutcomeApplied}},
	} {
		_, err := domain.RuleApplication.Decide(s, domain.UndoRuleApplication{Outcomes: outcomes})
		if err != domain.ErrUndoOutcomes { //nolint:errorlint // the Decider returns it as it is
			t.Errorf("%s: %v, want ErrUndoOutcomes", name, err)
		}
	}

	u := decidertest.Given(t, domain.RuleApplication, applied, undone).State()
	if !u.Undone || u.Restored() != 1 || u.Skipped() != 0 {
		t.Errorf("undone state = %+v, want undone with 1 restored", u)
	}
}
