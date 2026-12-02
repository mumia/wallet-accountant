# 06: Hand-off note for `wallet-accountant-ui`

**What to build:** once tickets 01–04 are merged, write a note for the UI repo explaining what the API adds since `v0.13.0`, so the UI's spec can be written from it. It goes in the UI repo's `.scratch/budgets/issues/` as a `needs-triage` issue, following that repo's `docs/agents/issue-tracker.md`.

**Blocked by:** 04

**Status:** ready-for-agent

- [ ] **Not breaking:** every addition is new, so `v0.14.0` can be deployed ahead of the UI
- [ ] Budgets only on root Income and Expense Categories; monthly or yearly; changes from a month on (any month, past included); kind switches only from a January
- [ ] Month overrides, and `dropped_overrides` on a change that ends a Budget or switches it to yearly (worth a confirmation in the UI)
- [ ] The month and year views: planned, actual, remaining, sub-tree breakdown, unbudgeted roots, yearly roots without `planned` in the month view, the `uncategorised` and `not_converted` notes
- [ ] Moving a budgeted root merges its Budget into the new root, later and irreversibly: the UI should warn before such a move
- [ ] The `invalid-budget` reasons mapped to field errors
- [ ] Examples: a plan with a change and an override, a month view, a year view
- [ ] The tag to pin (`v0.14.0`)
