package domain

import (
	"slices"
	"time"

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

// PeriodInYear returns the period of the Budget in the year: the one in
// force in any of its months, since a year never mixes the two; false when
// the Category has no Budget in the year.
func (p Plan) PeriodInYear(y Year) (Period, bool) {
	for m := range y.Months() {
		if period, ok := p.PeriodIn(m); ok {
			return period, true
		}
	}

	return "", false
}

// PlannedForYear returns the amount planned for the year: the yearly amount
// when the Category is yearly that year, the sum of its months' PlannedFor
// when it is monthly; false when it has no Budget in the year.
func (p Plan) PlannedForYear(y Year) (sharedkernel.Decimal, bool) {
	if c, ok := p.inForce(y.January()); ok && !c.Ends() && c.Period == Yearly {
		return *c.Amount, true
	}

	var (
		sum     sharedkernel.Decimal
		planned bool
	)

	for m := range y.Months() {
		if amount, ok := p.PlannedFor(m); ok {
			sum, planned = sum.Add(amount), true
		}
	}

	return sum, planned
}

// switchesOutsideJanuary reports whether a change of the plan is yearly,
// or switches period from the Budget in force before it, without starting
// in a January: either would leave a year with both periods.
func (p Plan) switchesOutsideJanuary() bool {
	for i, c := range p.Changes {
		if c.From.month == time.January {
			continue
		}

		if c.Period != Monthly {
			return true
		}

		if i > 0 && !p.Changes[i-1].Ends() && p.Changes[i-1].Period != c.Period {
			return true
		}
	}

	return false
}
