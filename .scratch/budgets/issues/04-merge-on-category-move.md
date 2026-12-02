# 04: Merge a moved root's Budget into its new root

**What to build:** when a root Category with a Budget is moved under another Category, its Budget merges into its new root's Budget across its whole history (ADR-0028). Spec: `../spec.md`, "Periods and plans" (`Merge`) and "Merge on move".

**Blocked by:** 03

**Status:** resolved

- [x] Domain: `Merge(root, moved)`, year by year in the root's kind: monthly into yearly adds up the twelve real months, overrides included; yearly into monthly is ÷ 12 rounded down to the currency's decimals, with the remainder added to December as an override. Then the plans are added up per period, a period empty on both sides stays empty, and a root with no Budget takes the moved plan unchanged. Table tests for every case in the spec
- [x] Events `budget.merged` (on the root, with the moved Category's ID and the resulting plan) and `budget.mergedaway` (on the moved Category, leaving it empty)
- [x] The `planning.budget-merge` forwarding handler on `category.moved`: skips a move to the root level and a Category with an empty plan; finds the new root of the named parent through the Ledger query as it stands now; records both events in one database transaction, in Category ID order. The Ledger's move command doesn't change
- [x] HTTP tests: moving a budgeted root under another root's sub-Category merges into that root; the moved Category's plan is empty afterwards; moving it back out leaves it unbudgeted; a monthly root absorbing a yearly one, and the other way round
- [x] `docs/architecture/consistency.md`: Move Category's deferred effect, the Budget merge
- [x] `make generate`, `make lint` and `make test-integration` pass
- [x] After merge: annotated tag `v0.14.0` on the merge commit
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-02, implementation notes:
  - Domain: `Merge(root, moved, decimals, through)` in `domain/merge.go`. It works year by year over both plans and builds an ordinary plan, with a change only where the added-up recurring amount changes and an override only where a month's sum differs from it. Commands `MergeBudget` and `MergeBudgetAway`.
  - Events `io.walletaccountant.planning.budget.merged.v1` (`categoryid`, `movedcategoryid`, `plan`) and `…mergedaway.v1` (`categoryid`). Merged away, the fold keeps an empty list of changes, so the `budgets` read model still counts it as empty.
  - Handler: `planning.budget-merge` (`wiring/planning.go`) reads `category.moved` through the Ledger's new `CategoryMovedIn`, and runs `app.BudgetMerges.Moved` in the handler's transaction. A parent whose root is now the moved Category itself (it was moved again since) merges nothing.
  - The contract has no new shape. `getBudget`'s description now says a moved root's Budget merges into its new root's.
  - `sharedkernel.DecimalFromInt`, since depguard keeps shopspring out of the domain.
  - Tests: `merge_test.go` (table tests), the Decider tests in `budget_test.go`, and HTTP tests in `merge_integration_test.go`.
  - The December remainder is decided with the user and noted on the spec.
