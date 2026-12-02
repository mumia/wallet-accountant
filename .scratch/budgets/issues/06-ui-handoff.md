# 06: Hand-off note for `wallet-accountant-ui`

**What to build:** once tickets 01–04 are merged, write a note for the UI repo explaining what the API adds since `v0.13.0`, so the UI's spec can be written from it. It goes in the UI repo's `.scratch/budgets/issues/` as a `needs-triage` issue, following that repo's `docs/agents/issue-tracker.md`.

**Blocked by:** 04

**Status:** resolved

- [x] **Not breaking:** every addition is new, so `v0.14.0` can be deployed ahead of the UI
- [x] Budgets only on root Income and Expense Categories; monthly or yearly; changes from a month on (any month, past included); kind switches only from a January
- [x] Month overrides, and `dropped_overrides` on a change that ends a Budget or switches it to yearly (worth a confirmation in the UI)
- [x] The month and year views: planned, actual, remaining, sub-tree breakdown, unbudgeted roots, yearly roots without `planned` in the month view, the `uncategorised` and `not_converted` notes
- [x] Moving a budgeted root merges its Budget into the new root, later and irreversibly: the UI should warn before such a move
- [x] The `invalid-budget` reasons mapped to field errors
- [x] Examples: a plan with a change and an override, a month view, a year view
- [x] The tag to pin (`v0.14.0`)

## Comments

- 2026-12-02: written as `../wallet-accountant-ui/.scratch/budgets/issues/01-backend-hand-off.md` (`needs-triage`), from the contract at `v0.14.0`. Besides the checklist, it flags what the spec left implicit: in the month view `actual_total` counts yearly and unbudgeted roots while `actual_net` leaves yearly roots out, so the two don't reconcile; `remaining` is `planned − actual` on both sides, so its sign means opposite things for Income and Expense; `setBudgetOverride` takes no Idempotency-Key; the merge on move is eventual, so the new root's plan may read stale right after the move; and a merged-away Category drops out of `listBudgets`.
