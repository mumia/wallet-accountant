# 02: Yearly Budgets, switching kind and the year view

**What to build:** yearly Budgets, switching a Category between monthly and yearly from a January, and the year view. Spec: `../spec.md`, "Periods and plans", "Views" and "Contract".

**Blocked by:** 01

**Status:** resolved

- [x] Domain: `YEARLY` changes, and `PlannedFor(year)` (the yearly amount, or the sum of the twelve monthly amounts). A `YEARLY` change, or one that switches kind, must start in a January (`NOT_FROM_JANUARY`). Table tests, including a switch to yearly and back
- [x] `changeBudget` takes `YEARLY` (remove 01's 400)
- [x] The month view: a yearly root shows its actual, `period: YEARLY`, and no `planned`, and it doesn't count in `planned_net`
- [x] `getBudgetYear`: the month view's shape, with `planned` = `PlannedFor(year)` for monthly and yearly roots, and `actual` for the year so far
- [x] HTTP tests: `NOT_FROM_JANUARY`; the year view adding up monthly and yearly roots; a yearly root in the month view
- [x] `make generate`, `make lint` and `make test-integration` pass
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-02, implementation notes:
  - Domain: `Plan.PlannedForYear`, `Plan.PeriodInYear` and `Year.Months` in `internal/planning/domain`. `ErrYearlyNotSupported` is gone; `NOT_FROM_JANUARY` is checked on the plan the change would leave (`switchesOutsideJanuary`), so it also refuses ending a yearly Budget mid-year (with either period) and a change that would leave a *later* change switching period outside a January.
  - App: the month and year views share one builder (`span` in `app/view.go`); `MonthView` and `YearView` embed `View`.
  - Contract: `getBudgetYear` (`GET …/budget-years/{year}`, `year` written YYYY) and the `BudgetYear` schema, the month view's shape with `year` as an integer. `BudgetPeriod` and `changeBudget` no longer say `YEARLY` is unsupported.
  - The year view's nets count yearly roots too, and `actual` is every booked row in the year. `overridden` is always false until ticket 03. See the spec's Comments.
  - Tests: domain table and Decider tests (a switch to yearly and back, every `NOT_FROM_JANUARY` case), a view unit test, and HTTP tests in `yearly_integration_test.go`.
