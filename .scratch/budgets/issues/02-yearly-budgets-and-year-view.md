# 02: Yearly Budgets, switching kind and the year view

**What to build:** yearly Budgets, switching a Category between monthly and yearly from a January, and the year view. Spec: `../spec.md`, "Periods and plans", "Views" and "Contract".

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] Domain: `YEARLY` changes, and `PlannedFor(year)` (the yearly amount, or the sum of the twelve monthly amounts). A `YEARLY` change, or one that switches kind, must start in a January (`NOT_FROM_JANUARY`). Table tests, including a switch to yearly and back
- [ ] `changeBudget` takes `YEARLY` (remove 01's 400)
- [ ] The month view: a yearly root shows its actual, `period: YEARLY`, and no `planned`, and it doesn't count in `planned_net`
- [ ] `getBudgetYear`: the month view's shape, with `planned` = `PlannedFor(year)` for monthly and yearly roots, and `actual` for the year so far
- [ ] HTTP tests: `NOT_FROM_JANUARY`; the year view adding up monthly and yearly roots; a yearly root in the month view
- [ ] `make generate`, `make lint` and `make test-integration` pass
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
