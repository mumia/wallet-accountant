# 03: Month overrides

**What to build:** setting and clearing a monthly Budget's amount for one month. Spec: `../spec.md`, "Periods and plans" and "Contract".

**Blocked by:** 02

**Status:** resolved

- [x] Domain: overrides in the plan. `PlannedFor(month)` gives the override first. `PlannedFor(year)` of a monthly year includes them. An override needs the Category to be monthly that month (`NOT_MONTHLY`). 0 is allowed. Overrides survive changes to the recurring amount. A switch to yearly from year Y drops the overrides from Y on, and an end from month X drops them from X on. The change records which overrides it dropped
- [x] Events `budget.overrideset` and `budget.overridecleared`
- [x] `setBudgetOverride` (`PUT`) and `clearBudgetOverride` (`DELETE`, 204 also when there is none). `changeBudget` answers `dropped_overrides`. `getBudget` lists `overrides`
- [x] The month view sets `overridden`
- [x] HTTP tests: an override wins, survives a change, is dropped by a switch or an end and listed in `dropped_overrides`; `NOT_MONTHLY`; the year view includes overrides
- [x] `docs/architecture/consistency.md`: Set and Clear override rows
- [x] `make generate`, `make lint` and `make test-integration` pass
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-02, implementation notes:
  - Domain: `Override`, and `Plan.Overrides` (sorted by month, stored in the fold's plan JSON, so no migration). `PlannedFor(month)` gives the override first; `PlannedForYear` adds it up with the rest. `WithOverride`, `WithoutOverride`, `Overridden`, `OverriddenInYear`. New commands `SetBudgetOverride` and `ClearBudgetOverride`, refusal `NOT_MONTHLY`.
  - Dropped overrides: `budget.changed` carries `droppedoverrides`, worked out as the overrides the change leaves in a month without a monthly Budget (`Plan.UnplannedOverrides`); the fold removes exactly those. See the spec's Comments for how that reads "from Y on".
  - Events `io.walletaccountant.planning.budget.overrideset.v1` and `…overridecleared.v1`.
  - Contract: `setBudgetOverride` (`PUT …/budgets/{category_id}/overrides/{month}`, body `BudgetOverrideSetting { amount }`, 200 with the Budget) and `clearBudgetOverride` (`DELETE`, 204). `changeBudget` and `BudgetRoot.overridden` describe overrides now.
  - `overridden` in the year view: true when some month's plan in the year is an override.
  - `docs/architecture/consistency.md`: Set and Clear Budget override rows; the Change Budget row also now says `NOT_FROM_JANUARY` (left from ticket 02) and that it drops overrides.
  - Tests: plan table tests, Decider tests, a view unit test, and HTTP tests in `overrides_integration_test.go`.
