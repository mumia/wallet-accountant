# 01: Budget actuals, monthly Budgets and the month view

**What to build:** the deferred handler that collects Budget actuals from the Ledger's Transaction events; monthly Budgets set, changed and ended from a month on; reading plans; and the month view. Spec: `../spec.md`, "Periods and plans", "Budget aggregate", "Actuals", "Views" and "Contract".

**Blocked by:** none

**Status:** resolved

- [x] Domain: `Period` (month, year) and the plan value with **changes** only (monthly kind in this ticket): `PlannedFor(month)`. A change replaces the plan from its month until the next later change. Ending means a change with no amount. The same change again records nothing. Table tests
- [x] The `Budget` Decider (`budget.changed`), one stream per root Category keyed by its ID, with a stored fold and the `budgets` read model (RLS)
- [x] Ports: a Ledger query for the Household's Category tree (ID, parent, kind, name, internal role) and a Households query for the Base currency
- [x] Validation: a root (`NOT_A_ROOT_CATEGORY`), the Household's (`invalid-category`), not Internal (`internal-category`), amount ≥ 0 (`NEGATIVE_AMOUNT`), in the Base currency with its decimals (`INVALID_AMOUNT`). A `YEARLY` change is 400 until 02
- [x] The `planning.budget-actuals` forwarding handler in `wiring.handlers()`, writing `budget_actual_postings` (RLS; indexes on `(household_id, month)` and `transaction_id`) from `transaction.recorded` (one row per Category Posting, Transaction-date month, Account-side sign) and `transaction.categoryset` (rows moved to the new Category). Its first start replays the whole history
- [x] `changeBudget`, `listBudgets` and `getBudget`, with the Idempotency-Key on the write
- [x] `getBudgetMonth`: Income and Expense trees of the roots that have a Budget or activity, with `planned`, `actual`, `remaining` and the sub-tree breakdown; totals; `planned_net` and `actual_net`; the `uncategorised` and `not_converted` notes. Rolled up when read under the current tree
- [x] The `invalid-budget` problem type
- [x] HTTP tests: the spec's actuals list (Accept, cash, reversal, Transfer leg, `changeTransaction`, Rule apply, sub-Category, move, Uncategorised, another currency), the validation cases, another Household (404)
- [x] `docs/architecture/consistency.md`: a Change Budget row
- [x] `make generate` (ogen, Bruno), `make lint` and `make test-integration` pass
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-02, implementation notes:
  - Domain: `internal/planning/domain` (`period.go`, `plan.go`, `budget.go`). Ending is a change with no amount, kept with its period. A `YEARLY` change, or an unknown period, is 400 (`ErrYearlyNotSupported`, `ErrUnknownPeriod`).
  - **Not as the spec says:** the Budget stream's ID is a UUIDv5 of the Category's ID (`app.BudgetStreamID`), because the event store's `UNIQUE (subject, streamversion)` spans every stream type and the Category's own stream already has its ID. `budget.changed` carries `categoryid`, and `budgets` is keyed by `stream_id` with a unique `category_id`. See the spec's Comments.
  - Ports: Ledger `Categories` (served by `Categories.ListIn`; the Ledger's `app.Category` now carries `InternalRole`) and Households `BaseCurrency`. The wiring adapters are in `internal/wiring/planning.go`, with the `planning.budget-actuals` handler. The Ledger publishes `TransactionRecordedIn` and `TransactionRecategorisedIn` (`internal/ledger/app/published.go`), so Planning never decodes Ledger events.
  - `budget_actual_postings` keeps `original_transaction_id`, so money in and out net a reversal with its original. The PK `(transaction_id, posting)` is the transaction_id index.
  - The contract already holds every Budget schema, including `overrides`, `dropped_overrides` (always empty for now) and every `invalid-budget` reason, so tickets 02 and 03 change no shape.
  - Tests: domain table and Decider tests, a month-view unit test (`app/view_test.go`), RLS tests, and HTTP tests in `internal/planning/adapters/http/`.
