package domain

import (
	"slices"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// Period is how often a Budget's recurring amount applies.
type Period string

// The periods.
const (
	Monthly Period = "MONTHLY"
	Yearly  Period = "YEARLY"
)

// Change is a recurring amount that applies from a month onward, until a
// later change takes over. A change without an amount ends the Budget from
// its month.
type Change struct {
	From   Month                 `json:"from"`
	Period Period                `json:"period"`
	Amount *sharedkernel.Decimal `json:"amount,omitempty"`
}

// Ends reports whether the change ends the Budget.
func (c Change) Ends() bool { return c.Amount == nil }

// same reports whether both are the same change: from the same month, of
// the same period, with the same amount or both without one.
func (c Change) same(o Change) bool {
	if c.From != o.From || c.Period != o.Period || c.Ends() != o.Ends() {
		return false
	}

	return c.Ends() || c.Amount.Equal(*o.Amount)
}

// Plan is a Category's Budget as a pure value: its changes, sorted by
// month, at most one from each month. The empty Plan is no Budget.
type Plan struct {
	Changes []Change `json:"changes"`
}

// Empty reports whether the plan has no changes: the Category has never had
// a Budget, or it was merged away.
func (p Plan) Empty() bool { return len(p.Changes) == 0 }

// With returns the plan with the change, which replaces the plan from its
// month until the next later change, which stays. It reports false, and
// returns p unchanged, for the same change again.
func (p Plan) With(c Change) (Plan, bool) {
	i, found := slices.BinarySearchFunc(p.Changes, c.From, func(e Change, m Month) int { return e.From.Compare(m) })
	if found && p.Changes[i].same(c) {
		return p, false
	}

	changes := slices.Clone(p.Changes)
	if found {
		changes[i] = c
	} else {
		changes = slices.Insert(changes, i, c)
	}

	return Plan{Changes: changes}, true
}

// inForce returns the change in force in the month: the latest from that
// month or before it.
func (p Plan) inForce(m Month) (Change, bool) {
	for i := len(p.Changes) - 1; i >= 0; i-- {
		if !m.Before(p.Changes[i].From) {
			return p.Changes[i], true
		}
	}

	return Change{}, false
}

// PeriodIn returns the period of the Budget in force in the month; false
// when the Category has no Budget then.
func (p Plan) PeriodIn(m Month) (Period, bool) {
	c, ok := p.inForce(m)
	if !ok || c.Ends() {
		return "", false
	}

	return c.Period, true
}

// PlannedFor returns the amount planned for the month: the recurring amount
// in force, when the Category is monthly then; false otherwise.
func (p Plan) PlannedFor(m Month) (sharedkernel.Decimal, bool) {
	c, ok := p.inForce(m)
	if !ok || c.Ends() || c.Period != Monthly {
		return sharedkernel.Decimal{}, false
	}

	return *c.Amount, true
}
