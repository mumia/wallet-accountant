package domain_test

import (
	"testing"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

func month(s string) domain.Month {
	m, err := domain.ParseMonth(s)
	if err != nil {
		panic(err)
	}

	return m
}

func amount(s string) *sharedkernel.Decimal {
	d, err := sharedkernel.ParseDecimal(s)
	if err != nil {
		panic(err)
	}

	return &d
}

func monthly(from, value string) domain.Change {
	return domain.Change{From: month(from), Period: domain.Monthly, Amount: amount(value)}
}

func yearly(from, value string) domain.Change {
	return domain.Change{From: month(from), Period: domain.Yearly, Amount: amount(value)}
}

func ending(from string) domain.Change {
	return domain.Change{From: month(from), Period: domain.Monthly}
}

func planOf(changes ...domain.Change) domain.Plan {
	var p domain.Plan
	for _, c := range changes {
		p, _ = p.With(c)
	}

	return p
}

func TestParsingAMonth(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{"2027-01": "2027-01", "2026-12": "2026-12"} {
		m, err := domain.ParseMonth(in)
		if err != nil || m.String() != want {
			t.Errorf("ParseMonth(%q) = %v, %v; want %s", in, m, err, want)
		}
	}

	for _, in := range []string{"", "2027-13", "2027-1", "27-01", "2027-01-01"} {
		if _, err := domain.ParseMonth(in); err == nil {
			t.Errorf("ParseMonth(%q) accepted it", in)
		}
	}

	if got := month("2026-12").Next(); got != month("2027-01") {
		t.Errorf("the month after 2026-12 = %s, want 2027-01", got)
	}
}

// A change replaces the plan from its month until the next later change,
// which stays; ending is a change without an amount (budgets spec "Periods
// and plans").
func TestPlannedForAMonth(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		plan domain.Plan
		want map[string]string // month → planned; "" for none
	}{
		"no Budget": {
			plan: domain.Plan{},
			want: map[string]string{"2027-01": ""},
		},
		"from a month onward": {
			plan: planOf(monthly("2027-01", "1000")),
			want: map[string]string{"2026-12": "", "2027-01": "1000", "2031-06": "1000"},
		},
		"a later change takes over": {
			plan: planOf(monthly("2027-01", "1000"), monthly("2027-04", "1100")),
			want: map[string]string{"2027-03": "1000", "2027-04": "1100", "2028-01": "1100"},
		},
		"a change from April keeps a later change from July": {
			plan: planOf(monthly("2027-01", "1000"), monthly("2027-07", "1200"), monthly("2027-04", "1100")),
			want: map[string]string{"2027-03": "1000", "2027-04": "1100", "2027-06": "1100", "2027-07": "1200"},
		},
		"a change in the same month replaces it": {
			plan: planOf(monthly("2027-01", "1000"), monthly("2027-01", "900")),
			want: map[string]string{"2027-01": "900"},
		},
		"an end, with a resumption later": {
			plan: planOf(monthly("2027-01", "1000"), ending("2027-05"), monthly("2027-09", "800")),
			want: map[string]string{"2027-04": "1000", "2027-05": "", "2027-08": "", "2027-09": "800"},
		},
		"zero is a Budget": {
			plan: planOf(monthly("2027-01", "0")),
			want: map[string]string{"2027-01": "0"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for m, want := range tc.want {
				got, ok := tc.plan.PlannedFor(month(m))

				switch {
				case want == "" && ok:
					t.Errorf("PlannedFor(%s) = %s, want none", m, got)
				case want != "" && (!ok || !got.Equal(*amount(want))):
					t.Errorf("PlannedFor(%s) = %s, %v; want %s", m, got, ok, want)
				}
			}
		})
	}
}

func TestPeriodIn(t *testing.T) {
	t.Parallel()

	p := planOf(monthly("2027-01", "1000"), ending("2027-05"))

	if got, ok := p.PeriodIn(month("2027-02")); !ok || got != domain.Monthly {
		t.Errorf("PeriodIn(2027-02) = %q, %v; want MONTHLY", got, ok)
	}

	for _, m := range []string{"2026-12", "2027-05"} {
		if got, ok := p.PeriodIn(month(m)); ok {
			t.Errorf("PeriodIn(%s) = %q, want none", m, got)
		}
	}
}

// The same change again records nothing; any other change does.
func TestTheSameChangeAgainChangesNothing(t *testing.T) {
	t.Parallel()

	p := planOf(monthly("2027-01", "1000"), ending("2027-06"))

	for name, c := range map[string]domain.Change{
		"same amount":      monthly("2027-01", "1000.00"),
		"same end":         ending("2027-06"),
		"same, as written": monthly("2027-01", "1000"),
	} {
		if got, changed := p.With(c); changed || len(got.Changes) != 2 {
			t.Errorf("%s: With changed the plan to %+v", name, got)
		}
	}

	for name, c := range map[string]domain.Change{
		"another amount":     monthly("2027-01", "1001"),
		"an amount, not end": monthly("2027-06", "1000"),
		"an end, not amount": ending("2027-01"),
		"another month":      monthly("2027-02", "1000"),
	} {
		if _, changed := p.With(c); !changed {
			t.Errorf("%s: With changed nothing", name)
		}
	}

	// The plan it was called on stays as it was.
	if len(p.Changes) != 2 || !p.Changes[0].Amount.Equal(*amount("1000")) {
		t.Errorf("plan = %+v, want it untouched", p)
	}
}

// A yearly year plans its yearly amount and no month; a monthly year plans
// the sum of its months (budgets spec "Periods and plans").
func TestPlannedForAYear(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		plan   domain.Plan
		want   map[domain.Year]string // year → planned; "" for none
		months map[string]string      // month → planned; "" for none
	}{
		"no Budget": {
			plan: domain.Plan{},
			want: map[domain.Year]string{2027: ""},
		},
		"monthly: the twelve months added up": {
			plan: planOf(monthly("2027-01", "1000"), monthly("2027-04", "1100")),
			want: map[domain.Year]string{2026: "", 2027: "12900", 2028: "13200"},
		},
		"monthly from a month: only the months planned": {
			plan: planOf(monthly("2027-10", "100")),
			want: map[domain.Year]string{2027: "300"},
		},
		"monthly, ended mid-year": {
			plan: planOf(monthly("2027-01", "100"), ending("2027-04")),
			want: map[domain.Year]string{2027: "300", 2028: ""},
		},
		"yearly": {
			plan:   planOf(yearly("2027-01", "1200")),
			want:   map[domain.Year]string{2026: "", 2027: "1200", 2030: "1200"},
			months: map[string]string{"2027-01": "", "2027-12": ""},
		},
		"a switch to yearly and back": {
			plan: planOf(monthly("2026-01", "100"), yearly("2027-01", "1500"), monthly("2028-01", "90")),
			want: map[domain.Year]string{2026: "1200", 2027: "1500", 2028: "1080"},
			months: map[string]string{
				"2026-12": "100", "2027-01": "", "2027-06": "", "2028-01": "90",
			},
		},
		"yearly, ended from a January": {
			plan: planOf(yearly("2027-01", "1200"), domain.Change{From: month("2029-01"), Period: domain.Yearly}),
			want: map[domain.Year]string{2028: "1200", 2029: ""},
		},
		"zero is a Budget": {
			plan: planOf(yearly("2027-01", "0")),
			want: map[domain.Year]string{2027: "0"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for y, want := range tc.want {
				got, ok := tc.plan.PlannedForYear(y)

				switch {
				case want == "" && ok:
					t.Errorf("PlannedForYear(%s) = %s, want none", y, got)
				case want != "" && (!ok || !got.Equal(*amount(want))):
					t.Errorf("PlannedForYear(%s) = %s, %v; want %s", y, got, ok, want)
				}
			}

			for m, want := range tc.months {
				got, ok := tc.plan.PlannedFor(month(m))

				switch {
				case want == "" && ok:
					t.Errorf("PlannedFor(%s) = %s, want none", m, got)
				case want != "" && (!ok || !got.Equal(*amount(want))):
					t.Errorf("PlannedFor(%s) = %s, %v; want %s", m, got, ok, want)
				}
			}
		})
	}
}

func TestPeriodInYear(t *testing.T) {
	t.Parallel()

	p := planOf(monthly("2026-10", "100"), yearly("2027-01", "1500"), ending("2028-01"), monthly("2029-07", "10"))

	for y, want := range map[domain.Year]domain.Period{
		2025: "", 2026: domain.Monthly, 2027: domain.Yearly, 2028: "", 2029: domain.Monthly,
	} {
		got, ok := p.PeriodInYear(y)
		if got != want || ok != (want != "") {
			t.Errorf("PeriodInYear(%s) = %q, %v; want %q", y, got, ok, want)
		}
	}

	if got, ok := p.PeriodIn(month("2027-05")); !ok || got != domain.Yearly {
		t.Errorf("PeriodIn(2027-05) = %q, %v; want YEARLY", got, ok)
	}
}

func override(m, value string) domain.Override {
	return domain.Override{Month: month(m), Amount: *amount(value)}
}

func withOverrides(p domain.Plan, overrides ...domain.Override) domain.Plan {
	for _, o := range overrides {
		p, _ = p.WithOverride(o)
	}

	return p
}

// An override wins over the recurring amount in its month only, survives a
// change to the recurring amount, and can be 0 (budgets spec "Periods and
// plans").
func TestAnOverrideWins(t *testing.T) {
	t.Parallel()

	p := withOverrides(planOf(monthly("2027-01", "1000")), override("2027-12", "1500"), override("2027-08", "0"))

	for m, want := range map[string]string{"2027-11": "1000", "2027-12": "1500", "2027-08": "0", "2028-01": "1000"} {
		if got, ok := p.PlannedFor(month(m)); !ok || !got.Equal(*amount(want)) {
			t.Errorf("PlannedFor(%s) = %s, %v; want %s", m, got, ok, want)
		}
	}

	for m, want := range map[string]bool{"2027-12": true, "2027-08": true, "2027-11": false} {
		if got := p.Overridden(month(m)); got != want {
			t.Errorf("Overridden(%s) = %v, want %v", m, got, want)
		}
	}

	changed, _ := p.With(monthly("2027-06", "1100"))
	if got, ok := changed.PlannedFor(month("2027-12")); !ok || !got.Equal(*amount("1500")) {
		t.Errorf("after a change, PlannedFor(2027-12) = %s, %v; want the override's 1500", got, ok)
	}

	if got, _ := changed.PlannedFor(month("2027-11")); !got.Equal(*amount("1100")) {
		t.Errorf("after a change, PlannedFor(2027-11) = %s, want 1100", got)
	}

	if dropped := changed.UnplannedOverrides(); len(dropped) != 0 {
		t.Errorf("a change to the amount drops %+v, want nothing", dropped)
	}
}

func TestSettingAndClearingAnOverride(t *testing.T) {
	t.Parallel()

	p := withOverrides(planOf(monthly("2027-01", "1000")), override("2027-12", "1500"))

	if _, changed := p.WithOverride(override("2027-12", "1500.00")); changed {
		t.Error("the same override again changed the plan")
	}

	replaced, changed := p.WithOverride(override("2027-12", "1400"))
	if got, _ := replaced.PlannedFor(month("2027-12")); !changed || !got.Equal(*amount("1400")) {
		t.Errorf("replaced December = %s, %v; want 1400", got, changed)
	}

	cleared, changed := p.WithoutOverride(month("2027-12"))
	if got, _ := cleared.PlannedFor(month("2027-12")); !changed || !got.Equal(*amount("1000")) || len(cleared.Overrides) != 0 {
		t.Errorf("cleared December = %s, %v, overrides %+v; want 1000 and none", got, changed, cleared.Overrides)
	}

	if _, changed := p.WithoutOverride(month("2027-11")); changed {
		t.Error("clearing a month with no override changed the plan")
	}

	// The plan it was called on stays as it was.
	if len(p.Overrides) != 1 || !p.Overrides[0].Amount.Equal(*amount("1500")) {
		t.Errorf("plan = %+v, want it untouched", p)
	}
}

// A switch to yearly, or an end, leaves the months it covers without a
// monthly Budget: their overrides are the ones it drops. Those after a
// later change that is monthly stay.
func TestTheOverridesAChangeDrops(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		plan   domain.Plan
		change domain.Change
		want   []string
	}{
		"a switch to yearly drops from its January on": {
			plan:   withOverrides(planOf(monthly("2026-01", "100")), override("2026-12", "150"), override("2027-03", "90"), override("2028-12", "200")),
			change: yearly("2027-01", "1200"),
			want:   []string{"2027-03", "2028-12"},
		},
		"an end drops from its month on": {
			plan:   withOverrides(planOf(monthly("2027-01", "100")), override("2027-04", "90"), override("2027-05", "80"), override("2027-12", "150")),
			change: ending("2027-05"),
			want:   []string{"2027-05", "2027-12"},
		},
		"an end until a later resumption": {
			plan: withOverrides(planOf(monthly("2027-01", "100"), monthly("2027-09", "110")),
				override("2027-06", "90"), override("2027-12", "150")),
			change: ending("2027-05"),
			want:   []string{"2027-06"},
		},
		"a change to the amount drops nothing": {
			plan:   withOverrides(planOf(monthly("2027-01", "100")), override("2027-12", "150")),
			change: monthly("2027-01", "120"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			changed, _ := tc.plan.With(tc.change)
			dropped := changed.UnplannedOverrides()

			got := make([]string, 0, len(dropped))
			for _, o := range dropped {
				got = append(got, o.Month.String())
			}

			if len(got) != len(tc.want) {
				t.Fatalf("dropped %v, want %v", got, tc.want)
			}

			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("dropped %v, want %v", got, tc.want)
				}
			}

			if left := changed.WithoutOverrides(dropped); len(left.Overrides) != len(tc.plan.Overrides)-len(tc.want) {
				t.Errorf("left %+v after dropping %v", left.Overrides, got)
			}
		})
	}
}

// A monthly year adds up its months, overrides included.
func TestPlannedForAYearIncludesOverrides(t *testing.T) {
	t.Parallel()

	p := withOverrides(planOf(monthly("2027-01", "100")), override("2027-12", "250"), override("2027-08", "0"))

	if got, ok := p.PlannedForYear(2027); !ok || !got.Equal(*amount("1250")) {
		t.Errorf("PlannedForYear(2027) = %s, %v; want 1250 (10 × 100 + 250 + 0)", got, ok)
	}

	if !p.OverriddenInYear(2027) || p.OverriddenInYear(2028) {
		t.Errorf("OverriddenInYear = %v / %v, want true for 2027 only", p.OverriddenInYear(2027), p.OverriddenInYear(2028))
	}
}
