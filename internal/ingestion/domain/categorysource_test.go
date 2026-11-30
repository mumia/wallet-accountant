package domain_test

import (
	"slices"
	"testing"

	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

var (
	groceries = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000020")
	household = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000021")
	aRule     = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000022")
	otherRule = sharedkernel.MustParseID("0198f0a0-0000-7000-8000-000000000023")
)

func TestNormalise(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"  Café   LUA ":    "cafe lua",
		"MERCADONA":        "mercadona",
		"mercadona":        "mercadona",
		"Pão\tde\nAçúcar":  "pao de acucar",
		"ÀÉÎÕÜ ñ ç":        "aeiou n c",
		"":                 "",
		" \t ":             "",
		"SUMUP *CAFE  LUA": "sumup *cafe lua",
	} {
		if got := domain.Normalise(in); got != want {
			t.Errorf("Normalise(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDescriptionKey(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"COMPRA 4532 MERCADONA 12/11": "compra mercadona /",
		"COMPRA 9911 MERCADONA 03/12": "compra mercadona /",
		"Frais de tenue de compte":    "frais de tenue de compte",
		"Débit différé":               "debit differe",
		"123 456":                     "",
	} {
		if got := domain.DescriptionKey(in); got != want {
			t.Errorf("DescriptionKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDirectionOf(t *testing.T) {
	t.Parallel()

	for amount, want := range map[string]domain.Direction{
		"10": domain.DirectionIn, "-10": domain.DirectionOut, "0": domain.DirectionOut,
	} {
		if got := domain.DirectionOf(dec(amount)); got != want {
			t.Errorf("DirectionOf(%s) = %s, want %s", amount, got, want)
		}
	}
}

func TestSourceOf(t *testing.T) {
	t.Parallel()

	suggestions := []domain.CategorySuggestion{
		{CategoryID: groceries, Source: domain.SuggestedByRule, RuleIDs: []sharedkernel.ID{aRule, otherRule}},
		{CategoryID: household, Source: domain.SuggestedAsSimilar},
	}

	for name, tc := range map[string]struct {
		category    sharedkernel.ID
		suggestions []domain.CategorySuggestion
		want        domain.CategorySource
	}{
		"a Rule's":       {groceries, suggestions, domain.CategorySource{Kind: domain.SourceRule, RuleIDs: []sharedkernel.ID{aRule, otherRule}}},
		"a similar one":  {household, suggestions, domain.CategorySource{Kind: domain.SourceLearned}},
		"a learned one":  {household, []domain.CategorySuggestion{{CategoryID: household, Source: domain.SuggestedLearned}}, domain.CategorySource{Kind: domain.SourceLearned}},
		"another":        {theTransaction, suggestions, domain.CategorySource{Kind: domain.SourceManual}},
		"no suggestions": {groceries, nil, domain.CategorySource{Kind: domain.SourceManual}},
		"Uncategorised":  {sharedkernel.NilID, suggestions, domain.CategorySource{}},
	} {
		got := domain.SourceOf(tc.category, tc.suggestions)
		if got.Kind != tc.want.Kind || len(got.RuleIDs) != len(tc.want.RuleIDs) {
			t.Errorf("%s: SourceOf = %+v, want %+v", name, got, tc.want)
		}
	}
}

func TestLearnedKeyOf(t *testing.T) {
	t.Parallel()

	withParty := domain.ImportedTransactionState{Party: " Café LUA", Description: "COMPRA 1234", Amount: dec("-3")}
	if k, ok := domain.LearnedKeyOf(withParty); !ok || k != (domain.LearnedKey{Key: "cafe lua", Direction: domain.DirectionOut}) {
		t.Errorf("with a Party: %+v, %v", k, ok)
	}

	noParty := domain.ImportedTransactionState{Description: "INTERESES 2026", Amount: dec("1.20")}
	if k, ok := domain.LearnedKeyOf(noParty); !ok ||
		k != (domain.LearnedKey{ByDescription: true, Key: "intereses", Direction: domain.DirectionIn}) {
		t.Errorf("without a Party: %+v, %v", k, ok)
	}

	if _, ok := domain.LearnedKeyOf(domain.ImportedTransactionState{Description: "0042", Amount: dec("1")}); ok {
		t.Error("a row with nothing to learn from has a key")
	}
}

func accepted(t *testing.T) []domain.ImportedTransactionEvent {
	t.Helper()

	return append(imported(t), domain.ImportedTransactionAccepted{TransactionID: theTransaction})
}

// An Accepted row records its Category and where it came from; the same
// again records nothing, and Reversal clears both (ADR-0027).
func TestCategorisingAnAcceptedRow(t *testing.T) {
	t.Parallel()

	rule := domain.CategorySource{Kind: domain.SourceRule, RuleIDs: []sharedkernel.ID{aRule}}

	decidertest.Given(t, domain.ImportedTransaction, accepted(t)...).
		When(domain.CategoriseImportedTransaction{TransactionID: theTransaction, CategoryID: groceries, Source: rule}).
		Then(domain.ImportedTransactionCategorised{CategoryID: groceries, Source: domain.SourceRule, RuleIDs: []sharedkernel.ID{aRule}})

	categorised := append(accepted(t), domain.ImportedTransactionCategorised{
		CategoryID: groceries, Source: domain.SourceRule, RuleIDs: []sharedkernel.ID{aRule},
	})

	decidertest.Given(t, domain.ImportedTransaction, categorised...).
		When(domain.CategoriseImportedTransaction{TransactionID: theTransaction, CategoryID: groceries, Source: rule}).
		Then()

	decidertest.Given(t, domain.ImportedTransaction, categorised...).
		When(domain.CategoriseImportedTransaction{
			TransactionID: theTransaction, CategoryID: groceries, Source: domain.CategorySource{Kind: domain.SourceManual},
		}).
		Then(domain.ImportedTransactionCategorised{CategoryID: groceries, Source: domain.SourceManual})

	decidertest.Given(t, domain.ImportedTransaction, categorised...).
		When(domain.CategoriseImportedTransaction{TransactionID: theTransaction}).
		Then(domain.ImportedTransactionCategorised{})

	s := decidertest.Given(t, domain.ImportedTransaction, categorised...).State()
	if s.CategoryID != groceries || s.Source.Kind != domain.SourceRule || len(s.Source.RuleIDs) != 1 {
		t.Errorf("categorised state = %+v", s)
	}

	reversed := append(slices.Clone(categorised), domain.ImportedTransactionReturnedToPending{TransactionID: theTransaction})
	if s := decidertest.Given(t, domain.ImportedTransaction, reversed...).State(); s.CategoryID != sharedkernel.NilID ||
		s.Source.Kind != "" {
		t.Errorf("a row returned to pending keeps its Category: %+v", s)
	}
}

func TestCategorisingRefusals(t *testing.T) {
	t.Parallel()

	manual := domain.CategorySource{Kind: domain.SourceManual}

	decidertest.Given(t, domain.ImportedTransaction, imported(t)...).
		When(domain.CategoriseImportedTransaction{TransactionID: theTransaction, CategoryID: groceries, Source: manual}).
		ThenError(domain.ErrImportedTransactionNotAccepted)

	decidertest.Given(t, domain.ImportedTransaction, accepted(t)...).
		When(domain.CategoriseImportedTransaction{TransactionID: otherTransaction, CategoryID: groceries, Source: manual}).
		ThenError(domain.ErrNotBookedByTransaction)

	decidertest.Given(t, domain.ImportedTransaction, accepted(t)...).
		When(domain.CategoriseImportedTransaction{TransactionID: theTransaction, CategoryID: groceries}).
		ThenError(domain.ErrCategorySourceWithoutCategory)

	decidertest.Given(t, domain.ImportedTransaction, accepted(t)...).
		When(domain.CategoriseImportedTransaction{TransactionID: theTransaction, Source: manual}).
		ThenError(domain.ErrCategorySourceWithoutCategory)

	decidertest.Given(t, domain.ImportedTransaction, accepted(t)...).
		When(domain.CategoriseImportedTransaction{
			TransactionID: theTransaction, CategoryID: groceries,
			Source: domain.CategorySource{Kind: domain.SourceManual, RuleIDs: []sharedkernel.ID{aRule}},
		}).
		ThenError(domain.ErrCategorySourceWithoutCategory)
}
