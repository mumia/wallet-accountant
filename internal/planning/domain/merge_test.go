package domain_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
)

// changesOf writes a plan's changes as "MONTHLY 2027-01 1000", "YEARLY
// 2027-01 1200" or "END 2027-05".
func changesOf(p domain.Plan) []string {
	out := []string{}

	for _, c := range p.Changes {
		if c.Ends() {
			out = append(out, "END "+c.From.String())

			continue
		}

		out = append(out, fmt.Sprintf("%s %s %s", c.Period, c.From, c.Amount.String()))
	}

	return out
}

// overridesOf writes a plan's overrides as "2027-12 233.37".
func overridesOf(p domain.Plan) []string {
	out := []string{}
	for _, o := range p.Overrides {
		out = append(out, fmt.Sprintf("%s %s", o.Month, o.Amount.String()))
	}

	return out
}

// Merging a moved root's plan into its new root's (budgets spec "Periods
// and plans", ADR-0028).
func TestMerge(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		root, moved domain.Plan
		through     domain.Year
		changes     []string
		overrides   []string
		months      map[string]string      // month → planned; "" for none
		years       map[domain.Year]string // year → planned; "" for none
	}{
		"monthly + monthly": {
			root:      withOverrides(planOf(monthly("2027-01", "1000")), override("2027-12", "1500")),
			moved:     withOverrides(planOf(monthly("2027-04", "200")), override("2027-08", "0")),
			through:   2027,
			changes:   []string{"MONTHLY 2027-01 1000", "MONTHLY 2027-04 1200"},
			overrides: []string{"2027-08 1000", "2027-12 1700"},
			months:    map[string]string{"2026-12": "", "2027-03": "1000", "2027-04": "1200", "2027-08": "1000", "2027-12": "1700", "2030-12": "1200"},
		},
		"monthly into a yearly root: the twelve real months, overrides included": {
			root:    planOf(yearly("2027-01", "1200")),
			moved:   withOverrides(planOf(monthly("2027-04", "100")), override("2027-12", "300")),
			through: 2027,
			changes: []string{"YEARLY 2027-01 2300", "YEARLY 2028-01 2400"},
			years:   map[domain.Year]string{2026: "", 2027: "2300", 2028: "2400", 2031: "2400"},
		},
		"yearly into a monthly root: ÷ 12, the remainder in December, added to its override": {
			root:      withOverrides(planOf(monthly("2027-01", "100")), override("2027-12", "150")),
			moved:     planOf(yearly("2027-01", "1000")),
			through:   2027,
			changes:   []string{"MONTHLY 2027-01 183.33"},
			overrides: []string{"2027-12 233.37"},
			months:    map[string]string{"2027-01": "183.33", "2027-12": "233.37", "2028-12": "183.33"},
			years:     map[domain.Year]string{2027: "2250", 2028: "2199.96"},
		},
		"the remainder up to the year of the move": {
			root:      planOf(monthly("2027-01", "100")),
			moved:     planOf(yearly("2027-01", "1000")),
			through:   2029,
			changes:   []string{"MONTHLY 2027-01 183.33"},
			overrides: []string{"2027-12 183.37", "2028-12 183.37", "2029-12 183.37"},
			years:     map[domain.Year]string{2027: "2200", 2029: "2200", 2030: "2199.96"},
		},
		"the remainder up to the last year either plan names": {
			root:      planOf(monthly("2027-01", "100"), monthly("2029-01", "110")),
			moved:     planOf(yearly("2027-01", "1000")),
			through:   2027,
			changes:   []string{"MONTHLY 2027-01 183.33", "MONTHLY 2029-01 193.33"},
			overrides: []string{"2027-12 183.37", "2028-12 183.37", "2029-12 193.37"},
			years:     map[domain.Year]string{2028: "2200", 2029: "2320", 2030: "2319.96"},
		},
		"a remainder of nothing needs no override": {
			root:    planOf(monthly("2027-01", "100")),
			moved:   planOf(yearly("2027-01", "1200")),
			through: 2027,
			changes: []string{"MONTHLY 2027-01 200"},
		},
		"into a root with no Budget: carried over unchanged": {
			root:      domain.Plan{},
			moved:     withOverrides(planOf(monthly("2027-01", "100"), yearly("2028-01", "900")), override("2027-06", "50")),
			through:   2027,
			changes:   []string{"MONTHLY 2027-01 100", "YEARLY 2028-01 900"},
			overrides: []string{"2027-06 50"},
		},
		"periods where only one side had a Budget": {
			root:    planOf(monthly("2027-01", "100"), ending("2027-07")),
			moved:   planOf(monthly("2027-05", "50"), ending("2027-10")),
			through: 2027,
			changes: []string{"MONTHLY 2027-01 100", "MONTHLY 2027-05 150", "MONTHLY 2027-07 50", "END 2027-10"},
			months:  map[string]string{"2027-04": "100", "2027-05": "150", "2027-07": "50", "2027-10": "", "2028-01": ""},
		},
		"a gap neither side planned stays empty": {
			root:    planOf(monthly("2027-01", "100"), ending("2027-03")),
			moved:   planOf(monthly("2027-06", "40")),
			through: 2027,
			changes: []string{"MONTHLY 2027-01 100", "END 2027-03", "MONTHLY 2027-06 40"},
			months:  map[string]string{"2027-04": "", "2027-06": "40"},
		},
		"a year the root has no Budget keeps the moved period": {
			root:    planOf(monthly("2027-01", "100")),
			moved:   planOf(yearly("2026-01", "1200")),
			through: 2027,
			changes: []string{"YEARLY 2026-01 1200", "MONTHLY 2027-01 200"},
			years:   map[domain.Year]string{2025: "", 2026: "1200", 2027: "2400"},
		},
		"a yearly root ending, the moved monthly going on": {
			root:    planOf(yearly("2027-01", "1200"), ending("2028-01")),
			moved:   planOf(monthly("2027-01", "10")),
			through: 2027,
			changes: []string{"YEARLY 2027-01 1320", "MONTHLY 2028-01 10"},
			years:   map[domain.Year]string{2027: "1320", 2028: "120"},
		},
		"empty + empty stays empty": {
			root:    domain.Plan{},
			moved:   domain.Plan{},
			through: 2027,
			changes: []string{},
		},
		"nothing moved leaves the root as it was": {
			root:    planOf(monthly("2027-01", "100")),
			moved:   domain.Plan{},
			through: 2027,
			changes: []string{"MONTHLY 2027-01 100"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := domain.Merge(tc.root, tc.moved, 2, tc.through)

			if c := changesOf(got); !slices.Equal(c, tc.changes) {
				t.Errorf("changes = %q, want %q", c, tc.changes)
			}

			want := tc.overrides
			if want == nil {
				want = []string{}
			}

			if o := overridesOf(got); !slices.Equal(o, want) {
				t.Errorf("overrides = %q, want %q", o, want)
			}

			for m, want := range tc.months {
				planned, ok := got.PlannedFor(month(m))

				switch {
				case want == "" && ok:
					t.Errorf("PlannedFor(%s) = %s, want none", m, planned)
				case want != "" && (!ok || !planned.Equal(*amount(want))):
					t.Errorf("PlannedFor(%s) = %s, %v; want %s", m, planned, ok, want)
				}
			}

			for y, want := range tc.years {
				planned, ok := got.PlannedForYear(y)

				switch {
				case want == "" && ok:
					t.Errorf("PlannedForYear(%s) = %s, want none", y, planned)
				case want != "" && (!ok || !planned.Equal(*amount(want))):
					t.Errorf("PlannedForYear(%s) = %s, %v; want %s", y, planned, ok, want)
				}
			}
		})
	}
}

// A merged plan is an ordinary one: the same changes and overrides again
// record nothing, and no year mixes the two periods.
func TestAMergedPlanIsAnOrdinaryPlan(t *testing.T) {
	t.Parallel()

	got := domain.Merge(
		withOverrides(planOf(monthly("2026-03", "100"), yearly("2028-01", "1000")), override("2027-12", "150")),
		withOverrides(planOf(yearly("2026-01", "500"), monthly("2027-01", "10"), ending("2027-09")), override("2027-02", "0")),
		2, 2027)

	for _, c := range got.Changes {
		if _, changed := got.With(c); changed {
			t.Errorf("%+v again changed the plan", c)
		}
	}

	for _, o := range got.Overrides {
		if _, changed := got.WithOverride(o); changed {
			t.Errorf("%+v again changed the plan", o)
		}
	}

	if dropped := got.UnplannedOverrides(); len(dropped) != 0 {
		t.Errorf("overrides in months that aren't monthly: %+v", dropped)
	}

	// 2026 is the root's monthly from March, plus 500 ÷ 12.
	for y, want := range map[domain.Year]string{2026: "1500", 2027: "1320", 2028: "1000"} {
		if planned, ok := got.PlannedForYear(y); !ok || !planned.Equal(*amount(want)) {
			t.Errorf("PlannedForYear(%s) = %s, %v; want %s", y, planned, ok, want)
		}
	}
}
