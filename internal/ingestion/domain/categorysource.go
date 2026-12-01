package domain

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// Normalise is how Rules and learned suggestions compare text: lower case,
// accents removed (Unicode NFD with combining marks dropped), every run of
// whitespace collapsed to one space, and trimmed. It is the only place this
// normalisation exists.
func Normalise(s string) string {
	var b strings.Builder

	space := false

	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case unicode.IsSpace(r):
			space = b.Len() > 0
			continue
		}

		if space {
			b.WriteByte(' ')

			space = false
		}

		b.WriteRune(unicode.ToLower(r))
	}

	return b.String()
}

// DescriptionKey is a description as learned suggestions compare it:
// normalised, with every digit removed and whitespace collapsed again, so
// the card numbers, dates and references banks put in descriptions don't
// tell two rows of one Party apart.
func DescriptionKey(description string) string {
	return Normalise(strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return ' '
		}

		return r
	}, description))
}

// Direction is which way a row's money moved.
type Direction string

// The directions. A zero amount counts as money out, as the Party rule
// does (BankNames.Party).
const (
	DirectionIn  Direction = "IN"
	DirectionOut Direction = "OUT"
)

// DirectionOf is the direction of a row with the amount.
func DirectionOf(amount sharedkernel.Decimal) Direction {
	if amount.IsPositive() {
		return DirectionIn
	}

	return DirectionOut
}

// SourceKind says where an Accepted row's Category came from (ADR-0027).
type SourceKind string

// The Category sources. A row in Uncategorised, or Accepted as a Transfer,
// has none (the empty SourceKind).
const (
	// SourceRule is a Category a Rule suggested, or a retroactive apply set.
	SourceRule SourceKind = "RULE"
	// SourceLearned is a learned or similar suggestion.
	SourceLearned SourceKind = "LEARNED"
	// SourceManual is any other Category, or any later recategorisation by a
	// User. A retroactive apply never overwrites it.
	SourceManual SourceKind = "MANUAL"
)

// CategorySource is where an Accepted row's Category came from: its Kind
// and, for SourceRule, every Rule that suggested it.
type CategorySource struct {
	Kind    SourceKind
	RuleIDs []sharedkernel.ID
}

// SuggestionSource says why a Category is suggested for a pending row.
type SuggestionSource string

// The suggestion sources, in the order they are tried: a later one is
// worked out only when the earlier ones found nothing.
const (
	SuggestedByRule    SuggestionSource = "RULE"
	SuggestedLearned   SuggestionSource = "LEARNED"
	SuggestedAsSimilar SuggestionSource = "SIMILAR"
)

// CategorySuggestion is a Category suggested for a pending row, why, and,
// for a Rule suggestion, every Rule that gives it.
type CategorySuggestion struct {
	CategoryID sharedkernel.ID
	Source     SuggestionSource
	RuleIDs    []sharedkernel.ID
}

// SourceOf is the Category source of a row Accepted to category with these
// suggestions: SourceRule with the Rules of the Rule suggestion for it;
// SourceLearned for a learned or similar one; SourceManual for any other
// Category; none for Uncategorised (the zero ID).
func SourceOf(category sharedkernel.ID, suggestions []CategorySuggestion) CategorySource {
	if category == sharedkernel.NilID {
		return CategorySource{}
	}

	for _, s := range suggestions {
		if s.CategoryID != category {
			continue
		}

		if s.Source == SuggestedByRule {
			return CategorySource{Kind: SourceRule, RuleIDs: s.RuleIDs}
		}

		return CategorySource{Kind: SourceLearned}
	}

	return CategorySource{Kind: SourceManual}
}

// SimilarityThreshold is the least trigram similarity (pg_trgm
// similarity()) of an Accepted row's normalised Party, or description, to a
// pending row's for its Category to be suggested as similar.
const SimilarityThreshold = 0.4

// MaxSimilarSuggestions is how many Categories similar suggestions give at
// most: the ones of the most similar rows.
const MaxSimilarSuggestions = 3

// LearnedKey is what learned suggestions look a pending row up by: its
// normalised Party, or, for a row with no Party, its DescriptionKey; and
// its direction.
type LearnedKey struct {
	ByDescription bool
	Key           string
	Direction     Direction
}

// LearnedKeyOf is the row's LearnedKey. ok is false for a row with neither
// a Party nor a description left after DescriptionKey: nothing to learn
// from.
func LearnedKeyOf(s ImportedTransactionState) (key LearnedKey, ok bool) {
	key.Direction = DirectionOf(s.Amount)

	if key.Key = Normalise(s.Party); key.Key != "" {
		return key, true
	}

	key.ByDescription, key.Key = true, DescriptionKey(s.Description)

	return key, key.Key != ""
}
