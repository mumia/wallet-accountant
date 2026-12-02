# 01: Budget actuals, monthly Budgets and the month view

**What to build:** the deferred handler that collects Budget actuals from the Ledger's Transaction events; monthly Budgets set, changed and ended from a month on; reading plans; and the month view. Spec: `../spec.md`, "Periods and plans", "Budget aggregate", "Actuals", "Views" and "Contract".

**Blocked by:** none

**Status:** ready-for-agent

- [ ] Domain: `Period` (month, year) and the plan value with **changes** only (monthly kind in this ticket): `PlannedFor(month)`. A change replaces the plan from its month until the next later change. Ending means a change with no amount. The same change again records nothing. Table tests
- [ ] The `Budget` Decider (`budget.changed`), one stream per root Category keyed by its ID, with a stored fold and the `budgets` read model (RLS)
- [ ] Ports: a Ledger query for the Household's Category tree (ID, parent, kind, name, internal role) and a Households query for the Base currency
- [ ] Validation: a root (`NOT_A_ROOT_CATEGORY`), the Household's (`invalid-category`), not Internal (`internal-category`), amount ≥ 0 (`NEGATIVE_AMOUNT`), in the Base currency with its decimals (`INVALID_AMOUNT`). A `YEARLY` change is 400 until 02
- [ ] The `planning.budget-actuals` forwarding handler in `wiring.handlers()`, writing `budget_actual_postings` (RLS; indexes on `(household_id, month)` and `transaction_id`) from `transaction.recorded` (one row per Category Posting, Transaction-date month, Account-side sign) and `transaction.categoryset` (rows moved to the new Category). Its first start replays the whole history
- [ ] `changeBudget`, `listBudgets` and `getBudget`, with the Idempotency-Key on the write
- [ ] `getBudgetMonth`: Income and Expense trees of the roots that have a Budget or activity, with `planned`, `actual`, `remaining` and the sub-tree breakdown; totals; `planned_net` and `actual_net`; the `uncategorised` and `not_converted` notes. Rolled up when read under the current tree
- [ ] The `invalid-budget` problem type
- [ ] HTTP tests: the spec's actuals list (Accept, cash, reversal, Transfer leg, `changeTransaction`, Rule apply, sub-Category, move, Uncategorised, another currency), the validation cases, another Household (404)
- [ ] `docs/architecture/consistency.md`: a Change Budget row
- [ ] `make generate` (ogen, Bruno), `make lint` and `make test-integration` pass
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
