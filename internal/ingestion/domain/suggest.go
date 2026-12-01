package domain

import (
	"cmp"
	"slices"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// SuggestingRule is an enabled Rule as suggestions use it, with what they
// need of its Category: its kind, for Fits, and its name, which orders
// conflicting Rule suggestions.
type SuggestingRule struct {
	ID           sharedkernel.ID
	Conditions   RuleConditions
	CategoryID   sharedkernel.ID
	CategoryKind CategoryKind
	CategoryName string
}

// SuggestionLookups are the learned and similar lookups the suggestion
// function asks, for a row's LearnedKey.
type SuggestionLookups interface {
	// Learned is the Category of the Household's latest Accepted row with
	// the key, if there is one.
	Learned(key LearnedKey) (sharedkernel.ID, bool)
	// Similar are the Categories of the Household's Accepted rows most
	// similar to the key, at most MaxSimilarSuggestions, most similar
	// first.
	Similar(key LearnedKey) []sharedkernel.ID
}

// Suggest is the Category suggestions for a pending row
// (rules-and-suggestions spec "Solution"), each step tried only when the
// ones before it found nothing:
//  1. every rule that matches the row and whose Category fits its
//     direction; rules agreeing on a Category give one suggestion naming
//     them all, and the suggestions are ordered by Category name (then
//     ID). Two or more are a conflict the User resolves;
//  2. the learned Category for the row's LearnedKey;
//  3. the similar Categories for it.
//
// It is never nil: no suggestion is an empty list.
func Suggest(row ImportedTransactionState, rules []SuggestingRule, lookups SuggestionLookups) []CategorySuggestion {
	if suggested := RuleSuggestions(row, rules); len(suggested) > 0 {
		return suggested
	}

	key, ok := LearnedKeyOf(row)
	if !ok {
		return []CategorySuggestion{}
	}

	if category, found := lookups.Learned(key); found {
		return []CategorySuggestion{{CategoryID: category, Source: SuggestedLearned}}
	}

	similar := lookups.Similar(key)
	out := make([]CategorySuggestion, 0, len(similar))

	for _, category := range similar {
		out = append(out, CategorySuggestion{CategoryID: category, Source: SuggestedAsSimilar})
	}

	return out
}

// RuleSuggestions is step 1 of Suggest alone: nil when no rule gives one.
func RuleSuggestions(row ImportedTransactionState, rules []SuggestingRule) []CategorySuggestion {
	var (
		out  []CategorySuggestion
		name = map[sharedkernel.ID]string{}
	)

	for _, r := range rules {
		if !r.Conditions.Matches(row) || !Fits(r.CategoryKind, row.Amount) {
			continue
		}

		n := slices.IndexFunc(out, func(s CategorySuggestion) bool { return s.CategoryID == r.CategoryID })
		if n < 0 {
			out = append(out, CategorySuggestion{CategoryID: r.CategoryID, Source: SuggestedByRule})
			n = len(out) - 1
			name[r.CategoryID] = Normalise(r.CategoryName)
		}

		out[n].RuleIDs = append(out[n].RuleIDs, r.ID)
	}

	slices.SortFunc(out, func(a, b CategorySuggestion) int {
		return cmp.Or(cmp.Compare(name[a.CategoryID], name[b.CategoryID]),
			cmp.Compare(a.CategoryID.String(), b.CategoryID.String()))
	})

	for _, s := range out {
		slices.SortFunc(s.RuleIDs, func(a, b sharedkernel.ID) int { return cmp.Compare(a.String(), b.String()) })
	}

	return out
}
