# 03: Month overrides

**What to build:** setting and clearing a monthly Budget's amount for one month. Spec: `../spec.md`, "Periods and plans" and "Contract".

**Blocked by:** 02

**Status:** ready-for-agent

- [ ] Domain: overrides in the plan. `PlannedFor(month)` gives the override first. `PlannedFor(year)` of a monthly year includes them. An override needs the Category to be monthly that month (`NOT_MONTHLY`). 0 is allowed. Overrides survive changes to the recurring amount. A switch to yearly from year Y drops the overrides from Y on, and an end from month X drops them from X on. The change records which overrides it dropped
- [ ] Events `budget.overrideset` and `budget.overridecleared`
- [ ] `setBudgetOverride` (`PUT`) and `clearBudgetOverride` (`DELETE`, 204 also when there is none). `changeBudget` answers `dropped_overrides`. `getBudget` lists `overrides`
- [ ] The month view sets `overridden`
- [ ] HTTP tests: an override wins, survives a change, is dropped by a switch or an end and listed in `dropped_overrides`; `NOT_MONTHLY`; the year view includes overrides
- [ ] `docs/architecture/consistency.md`: Set and Clear override rows
- [ ] `make generate`, `make lint` and `make test-integration` pass
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
