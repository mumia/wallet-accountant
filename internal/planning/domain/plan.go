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

// Override is a monthly Budget's amount for one month, which wins over its
// recurring amount.
type Override struct {
	Month  Month                `json:"month"`
	Amount sharedkernel.Decimal `json:"amount"`
}

// Plan is a Category's Budget as a pure value: its changes, sorted by
// month, at most one from each month, and its month overrides, sorted by
// month, each in a month the Category is monthly. The empty Plan is no
// Budget.
type Plan struct {
	Changes   []Change   `json:"changes"`
	Overrides []Override `json:"overrides,omitempty"`
}

// Empty reports whether the plan has no changes: the Category has never had
// a Budget, or it was merged away.
func (p Plan) Empty() bool { return len(p.Changes) == 0 }

// With returns the plan with the change, which replaces the plan from its
// month until the next later change, which stays. It reports false, and
// returns p unchanged, for the same change again. The overrides stay, even
// those in months the change leaves without a monthly Budget:
// UnplannedOverrides finds them.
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

	return Plan{Changes: changes, Overrides: p.Overrides}, true
}

// override returns the index of the month's override, or where it would
// go, and whether there is one.
func (p Plan) override(m Month) (int, bool) {
	return slices.BinarySearchFunc(p.Overrides, m, func(o Override, m Month) int { return o.Month.Compare(m) })
}

// WithOverride returns the plan with the override, replacing the month's
// existing one. It reports false, and returns p unchanged, for the same
// override again.
func (p Plan) WithOverride(o Override) (Plan, bool) {
	i, found := p.override(o.Month)
	if found && p.Overrides[i].Amount.Equal(o.Amount) {
		return p, false
	}

	overrides := slices.Clone(p.Overrides)
	if found {
		overrides[i] = o
	} else {
		overrides = slices.Insert(overrides, i, o)
	}

	return Plan{Changes: p.Changes, Overrides: overrides}, true
}

// WithoutOverride returns the plan without the month's override. It
// reports false, and returns p unchanged, when the month has none.
func (p Plan) WithoutOverride(m Month) (Plan, bool) {
	i, found := p.override(m)
	if !found {
		return p, false
	}

	return Plan{Changes: p.Changes, Overrides: slices.Delete(slices.Clone(p.Overrides), i, i+1)}, true
}

// UnplannedOverrides returns the overrides, by month, in months the
// Category isn't monthly: those a change dropped.
func (p Plan) UnplannedOverrides() []Override {
	var out []Override

	for _, o := range p.Overrides {
		if period, ok := p.PeriodIn(o.Month); !ok || period != Monthly {
			out = append(out, o)
		}
	}

	return out
}

// WithoutOverrides returns the plan without the months' overrides.
func (p Plan) WithoutOverrides(dropped []Override) Plan {
	if len(dropped) == 0 {
		return p
	}

	overrides := slices.DeleteFunc(slices.Clone(p.Overrides), func(o Override) bool {
		return slices.ContainsFunc(dropped, func(d Override) bool { return d.Month == o.Month })
	})

	return Plan{Changes: p.Changes, Overrides: overrides}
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

// PlannedFor returns the amount planned for the month when the Category is
// monthly then: its override if it has one, otherwise the recurring amount
// in force; false otherwise.
func (p Plan) PlannedFor(m Month) (sharedkernel.Decimal, bool) {
	c, ok := p.inForce(m)
	if !ok || c.Ends() || c.Period != Monthly {
		return sharedkernel.Decimal{}, false
	}

	if i, found := p.override(m); found {
		return p.Overrides[i].Amount, true
	}

	return *c.Amount, true
}

// Overridden reports whether the month's plan is an override.
func (p Plan) Overridden(m Month) bool {
	if period, ok := p.PeriodIn(m); !ok || period != Monthly {
		return false
	}

	_, found := p.override(m)

	return found
}

// OverriddenInYear reports whether some month's plan in the year is an
// override.
func (p Plan) OverriddenInYear(y Year) bool {
	for m := range y.Months() {
		if p.Overridden(m) {
			return true
		}
	}

	return false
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
