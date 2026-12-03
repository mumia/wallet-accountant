# 07: Hand-off note for `wallet-accountant-ui`

**What to build:** once tickets 01–05 are merged, write a note for the UI repo explaining what the API adds since `v0.14.0`, so the UI's spec can be written from it. It goes in the UI repo's `.scratch/scheduled-transactions/issues/` as a `needs-triage` issue, following that repo's `docs/agents/issue-tracker.md`.

**Blocked by:** 05

**Status:** ready-for-agent

- [ ] **Not breaking:** every addition is new, so `v0.15.0` can be deployed ahead of the UI
- [ ] Scheduled transactions:
  - a Category or a Counterpart Account, a signed amount, a tolerance, the recurrences, an end date or a number of Occurrences;
  - changes from a date onward, refused on or before a settled Occurrence;
  - delete refused once anything was ever settled.
- [ ] The Occurrences list: `UPCOMING`, `DUE` and `OVERDUE` with suggestions, then Confirm, Confirm all (per-item outcomes), Skip, Unskip and Unmatch
- [ ] The `scheduled_match` badge on Transactions. Unmatching after a reversal is eventual
- [ ] The Forecast: per-Account and total series, the lowest point, `not_converted`, the pending note, and Accounts with no balance
- [ ] The `MISSING_PAYMENT` Notification and its fields
- [ ] The `invalid-scheduled-transaction` and `invalid-occurrence-match` reasons mapped to field errors
- [ ] Examples: a Scheduled transaction with two terms, an Occurrences page with a suggestion, a Forecast
- [ ] The tag to pin (`v0.15.0`)
