# 04: Merge a moved root's Budget into its new root

**What to build:** when a root Category with a Budget is moved under another Category, its Budget merges into its new root's Budget across its whole history (ADR-0028). Spec: `../spec.md`, "Periods and plans" (`Merge`) and "Merge on move".

**Blocked by:** 03

**Status:** ready-for-agent

- [ ] Domain: `Merge(root, moved)`, year by year in the root's kind: monthly into yearly adds up the twelve real months, overrides included; yearly into monthly is ÷ 12 rounded down to the currency's decimals, with the remainder added to December as an override. Then the plans are added up per period, a period empty on both sides stays empty, and a root with no Budget takes the moved plan unchanged. Table tests for every case in the spec
- [ ] Events `budget.merged` (on the root, with the moved Category's ID and the resulting plan) and `budget.mergedaway` (on the moved Category, leaving it empty)
- [ ] The `planning.budget-merge` forwarding handler on `category.moved`: skips a move to the root level and a Category with an empty plan; finds the new root of the named parent through the Ledger query as it stands now; records both events in one database transaction, in Category ID order. The Ledger's move command doesn't change
- [ ] HTTP tests: moving a budgeted root under another root's sub-Category merges into that root; the moved Category's plan is empty afterwards; moving it back out leaves it unbudgeted; a monthly root absorbing a yearly one, and the other way round
- [ ] `docs/architecture/consistency.md`: Move Category's deferred effect, the Budget merge
- [ ] `make generate`, `make lint` and `make test-integration` pass
- [ ] After merge: annotated tag `v0.14.0` on the merge commit
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
