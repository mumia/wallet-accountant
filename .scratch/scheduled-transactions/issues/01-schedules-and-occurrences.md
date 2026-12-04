# 01: Scheduled transactions on a Category, and their Occurrences

**What to build:** the recurrence and schedule module, and the `ScheduledTransaction` aggregate for Category Scheduled transactions: created, read, listed, changed from a date, updated (name, window, end) and deleted. Also each Scheduled transaction's Occurrences with their date-derived states. Spec: `../spec.md`, "Recurrence and Occurrences", "Scheduled transaction aggregate", "Views and commands" and "Contract".

**Blocked by:** none

**Status:** resolved

- [x] Domain: the `Recurrence` value (`ONCE`, `WEEKLY` every N weeks, `MONTHLY` every N months on day D falling back to the last day, `YEARLY` with 29 February → 28 February), anchored at the start date or a change's `from_date`. Table tests from the spec's Recurrence list
- [x] Domain: the schedule value. Ordered **terms**, each from a date, plus an optional end date. A term covers dates up to the next term's `from_date`. `OccurrencesBetween(from, to)` and `EndAfter(count)`. Table tests from the spec's Schedules list
- [x] Domain: Occurrence states from the date and today in UTC (`UPCOMING`, `DUE` up to N days after the date, `OVERDUE` after that), with the settled states left for 03. N is `matching_window_days`: 5 by default, 0–31
- [x] The `ScheduledTransaction` Decider (`scheduledtransaction.created`, `.changed`, `.updated`, `.deleted`), with one stream per Scheduled transaction (UUIDv7), a stored fold and the `scheduled_transactions` read model (RLS). Add it to `rebuildTargets()`
- [x] Ports: a Ledger query for an Account (Household, kind, currency), plus the Category tree port Budgets already use
- [x] Validation (`invalid-scheduled-transaction`):
  - `BLANK_NAME`, `ZERO_AMOUNT`, `INVALID_AMOUNT` (Account currency and its decimals), `INVALID_TOLERANCE`;
  - `NO_CATEGORY_OR_TRANSFER`, and `CATEGORY_AND_TRANSFER`, which is also returned for a `counterpart_account_id` until 02;
  - `DIRECTION_MISMATCH` (ADR-0004), `INVALID_RECURRENCE`, `END_BEFORE_START`, `END_AND_COUNT`;
  - plus `invalid-account`, `invalid-category` and `internal-category`.
- [x] `occurrences` (1–999) turned into an end date when recorded
- [x] A change is a whole new term from `from_date`. It re-anchors the recurrence and replaces later terms. Changing nothing records nothing. `SETTLED_OCCURRENCE` lives in the Decider now, even though nothing can be settled until 03
- [x] Delete: a deleted Scheduled transaction isn't listed and reads as 404, and its fold row is kept, marked deleted. The `scheduled-transaction-settled` refusal is wired now and tested in 03
- [x] The endpoints, with the Idempotency-Key on writes:
  - `createScheduledTransaction`, `changeScheduledTransaction`, `updateScheduledTransaction` (`end_date: null` removes the end), `deleteScheduledTransaction`;
  - `listScheduledTransactions` (cursor, by name, `account_id` filter), `getScheduledTransaction` (with `next_occurrence`);
  - `listScheduledTransactionOccurrences` (`from`, `until`, at most 24 months).
- [x] The contract carries every field from the spec now, `counterpart_account_id`, `scheduled_match` and every reason included, so 02–05 change no shape
- [x] HTTP tests: each validation reason, another Household's Account or Scheduled transaction (404), a change keeping earlier Occurrences, an end, a delete
- [x] `docs/architecture/consistency.md`: Create, Change, Update and Delete Scheduled transaction rows
- [x] `make generate` (ogen, Bruno), `make lint` and `make test-integration` pass
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-03, implementation notes:
  - Domain: `internal/planning/domain` (`recurrence.go`, `schedule.go`, `scheduled_transaction.go`), with table tests for recurrences, schedules and states, and `decidertest` tests for the Decider.
  - Ports: Planning's Ledger port gained `LedgerAccounts.Account` (Household, kind, currency), served in `internal/wiring/planning.go` by the Ledger's `Accounts.AccountForImport`. The Category tree comes through the port Budgets already use.
  - Storage: `scheduled_transactions` (migration `000035`) is both the fold and the read model, as `budgets` is. It already has `counterpart_account_id`, `settlements` and `ever_settled`, so 02 and 03 need no change to it. `occurrence_settlements` is left for 03, which builds it.
  - Contract: this ticket adds its own seven operations, with every schema in its final shape: `counterpart_account_id` on requests and terms, `Occurrence.suggestion` and `transaction_id`, all five states, every `invalid-scheduled-transaction` reason, `Transaction.scheduled_match` and the `MISSING_PAYMENT` Notification fields. The operations of 03 and 04 (`matchOccurrence` and the rest, `listOccurrences`, `getForecast`) and the `invalid-occurrence-match` problem go in with their tickets, as the spec's "Contract" says, so no existing shape changes after this one.
  - Each term keeps the date it was recorded on (`RecordedOn`, from the event's time, not in the event), ready for 05's rule against Notifications for history. `scheduledtransaction.created` also carries the Account's currency.
- Decided while building this ticket; the spec says nothing on them, so challenge them in a comment:
  - **A `MONTHLY` term's first Occurrence** is the first day D on or after its anchor, then every N months. So from 2027-01-15, every 2 months on the 5th gives 2027-02-05, 2027-04-05 and so on.
  - **`interval` and `day_of_month` are only for the kinds that take them.** `interval` goes with `WEEKLY` and `MONTHLY`, `day_of_month` only with `MONTHLY`, and `YEARLY` has no interval. Anything else is `INVALID_RECURRENCE`. Read back, both are filled in.
  - **Any tolerance problem is `INVALID_TOLERANCE`:** below zero, another currency or too many decimal places.
  - **"Changing nothing records nothing":** a change replaces no later term, and the term in force on its date expects the same on the same dates. So the same values from a later date, in step with the recurrence, record nothing, while one out of step re-anchors and is recorded.
  - **`next_occurrence`** is the first Occurrence dated today or later, whatever its state.
  - **`listScheduledTransactionOccurrences`** takes both `from` and `until`. `until` can't be before `from` or more than 24 months after it (400).
  - **The limits on `matching_window_days` (0–31), `occurrences` (1–999) and the name (1–100 characters) are in the schema,** so breaking them is 400. A blank name after trimming is `BLANK_NAME`.
  - **An end date on the latest settled Occurrence's date is refused** (`SETTLED_OCCURRENCE`), as the spec says ("on or before"), even though an end on that date would keep it.
