# 07: Hand-off note for `wallet-accountant-ui`

**What to build:** once tickets 01–05 are merged, write a note for the UI repo explaining what the API adds since `v0.14.0`, so the UI's spec can be written from it. It goes in the UI repo's `.scratch/scheduled-transactions/issues/` as a `needs-triage` issue, following that repo's `docs/agents/issue-tracker.md`.

**Blocked by:** 05

**Status:** resolved

- [x] **Not breaking:** every addition is new, so `v0.15.0` can be deployed ahead of the UI
- [x] Scheduled transactions:
  - a Category or a Counterpart Account, a signed amount, a tolerance, the recurrences, an end date or a number of Occurrences;
  - changes from a date onward, refused on or before a settled Occurrence;
  - delete refused once anything was ever settled.
- [x] The Occurrences list: `UPCOMING`, `DUE` and `OVERDUE` with suggestions, then Confirm, Confirm all (per-item outcomes), Skip, Unskip and Unmatch
- [x] The `scheduled_match` badge on Transactions. Unmatching after a reversal is eventual
- [x] The Forecast: per-Account and total series, the lowest point, `not_converted`, the pending note, and Accounts with no balance
- [x] The `MISSING_PAYMENT` Notification and its fields
- [x] The `invalid-scheduled-transaction` and `invalid-occurrence-match` reasons mapped to field errors
- [x] Examples: a Scheduled transaction with two terms, an Occurrences page with a suggestion, a Forecast
- [x] The tag to pin (`v0.15.0`)

## Comments

### 2026-12-04, written

- Written as `../wallet-accountant-ui/.scratch/scheduled-transactions/issues/01-backend-hand-off.md` (`needs-triage`), from the contract on ticket 05's branch, which `v0.15.0` will carry. Its "Waits on backend" line says `v0.15.0` isn't tagged yet: update it once #76 merges and is tagged.
- Besides the checklist, it flags:
  - `matchOccurrence` and `skipOccurrence` are `PUT`, so the middleware ignores their Idempotency-Key (both are safe to repeat);
  - a `MISSING_PAYMENT` Notification's ID is a UUIDv5, so the UI mustn't order Notifications by ID;
  - a suggested Match already takes an Occurrence out of the Forecast and stops its Notification;
  - reversing one leg of a Transfer between two statement Accounts leaves an Occurrence Matched to the other leg Matched (ticket 06's spec comment);
  - an Account awaiting its first import has no `balance`, `lowest` or series;
  - Confirm all can fail as a whole on an unexpected error, with earlier items already confirmed.

### 2026-12-05, merged

- Merged in #78. The UI note's "Waits on backend" line already says `v0.15.0` is tagged.
