package domain

import "github.com/mumia/wallet-accountant/internal/sharedkernel"

// Merge returns the plan of a root, whose plan is root, once the plan of a
// Category moved under it, moved, has merged into it (ADR-0028). Year by
// year, the moved plan is converted into the root's period for that year:
// monthly into yearly adds up its twelve months' PlannedFor, overrides
// included; yearly into monthly divides by 12, rounded down to decimals
// (the currency's decimal places), with the remainder added to December as
// an override. The two plans are then added up per period. A period where
// neither had a Budget stays empty, and a root with no Budget takes the
// moved plan unchanged.
//
// A yearly amount with no end would need its December remainder every year
// from then on, and a plan holds only so many overrides: December gets the
// remainder up to the later of the last year either plan names, in a
// change or an override, and through, the year of the move. Later
// Decembers plan the rounded-down amount, as the other months do.
//
// The result is an ordinary plan, with a change only where the added-up
// recurring amount changes and an override only in a month whose added-up
// plan differs from it.
func Merge(root, moved Plan, decimals int, through Year) Plan {
	switch {
	case moved.Empty():
		return root
	case root.Empty():
		return moved
	}

	first := min(root.Changes[0].From.Year(), moved.Changes[0].From.Year())
	last := max(root.lastYear(), moved.lastYear(), through)

	var b planBuilder

	// Nothing changes in either plan after the last year, so the year
	// after it plans as every later year does.
	for y := first; y <= last+1; y++ {
		period, ok := root.PeriodInYear(y)
		if !ok {
			period, ok = moved.PeriodInYear(y)
		}

		switch {
		case !ok:
			b.none(y.January())
		case period == Yearly:
			b.yearly(y, root.yearPart(y).add(moved.yearPart(y)).planned)
		default:
			share := moved.monthlyShare(y, decimals, y <= last)
			for m := range y.Months() {
				b.monthly(m, root.monthPart(m).add(share(m)))
			}
		}
	}

	return b.plan
}

// part is what one plan gives a period: its recurring amount and what it
// plans, an override included; ok is false when it plans nothing then.
type part struct {
	recurring, planned sharedkernel.Decimal
	ok                 bool
}

func (p part) add(o part) part {
	switch {
	case !p.ok:
		return o
	case !o.ok:
		return p
	default:
		return part{recurring: p.recurring.Add(o.recurring), planned: p.planned.Add(o.planned), ok: true}
	}
}

// monthPart is the month's part of a plan monthly then.
func (p Plan) monthPart(m Month) part {
	c, ok := p.inForce(m)
	if !ok || c.Ends() || c.Period != Monthly {
		return part{}
	}

	planned, _ := p.PlannedFor(m)

	return part{recurring: *c.Amount, planned: planned, ok: true}
}

// yearPart is the year's part of a plan, its PlannedForYear.
func (p Plan) yearPart(y Year) part {
	planned, ok := p.PlannedForYear(y)

	return part{recurring: planned, planned: planned, ok: ok}
}

// monthlyShare returns each month's part of the year in a monthly root: the
// plan's own month when it is monthly, or its yearly amount divided by 12,
// rounded down to decimals, with the remainder in December when remainder
// is true.
func (p Plan) monthlyShare(y Year, decimals int, remainder bool) func(Month) part {
	if period, ok := p.PeriodInYear(y); !ok || period != Yearly {
		return p.monthPart
	}

	yearly, _ := p.PlannedForYear(y)
	share, rest := yearly.QuoRem(sharedkernel.DecimalFromInt(12), int32(decimals)) //nolint:gosec // at most 18 places

	return func(m Month) part {
		planned := share
		if remainder && m == NewMonth(int(y), 12) {
			planned = share.Add(rest)
		}

		return part{recurring: share, planned: planned, ok: true}
	}
}

// lastYear is the last year the plan names in a change or an override.
func (p Plan) lastYear() Year {
	last := p.Changes[len(p.Changes)-1].From.Year()
	if len(p.Overrides) > 0 {
		last = max(last, p.Overrides[len(p.Overrides)-1].Month.Year())
	}

	return last
}

// planBuilder builds a plan month by month, adding a change only where the
// Budget in force changes.
type planBuilder struct {
	plan Plan
}

func (b *planBuilder) change(c Change) {
	if n := len(b.plan.Changes); n > 0 {
		if b.plan.Changes[n-1].sameFrom(c) {
			return
		}
	} else if c.Ends() {
		return
	}

	b.plan.Changes = append(b.plan.Changes, c)
}

// none ends the Budget from the month.
func (b *planBuilder) none(m Month) { b.change(Change{From: m, Period: Monthly}) }

// yearly plans the amount for the year.
func (b *planBuilder) yearly(y Year, amount sharedkernel.Decimal) {
	b.change(Change{From: y.January(), Period: Yearly, Amount: &amount})
}

// monthly plans the month's part: its recurring amount, and an override
// where the month plans something else.
func (b *planBuilder) monthly(m Month, p part) {
	if !p.ok {
		b.none(m)

		return
	}

	b.change(Change{From: m, Period: Monthly, Amount: &p.recurring})

	if !p.planned.Equal(p.recurring) {
		b.plan.Overrides = append(b.plan.Overrides, Override{Month: m, Amount: p.planned})
	}
}

// sameFrom reports whether c plans as o, whatever their months: both end
// the Budget, or both have the same period and amount.
func (c Change) sameFrom(o Change) bool {
	if c.Ends() || o.Ends() {
		return c.Ends() && o.Ends()
	}

	return c.Period == o.Period && c.Amount.Equal(*o.Amount)
}
