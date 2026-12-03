# 01: Scheduled transactions on a Category, and their Occurrences

**What to build:** the recurrence and schedule module, and the `ScheduledTransaction` aggregate for Category Scheduled transactions: created, read, listed, changed from a date, updated (name, window, end) and deleted. Also each Scheduled transaction's Occurrences with their date-derived states. Spec: `../spec.md`, "Recurrence and Occurrences", "Scheduled transaction aggregate", "Views and commands" and "Contract".

**Blocked by:** none

**Status:** ready-for-agent

- [ ] Domain: the `Recurrence` value (`ONCE`, `WEEKLY` every N weeks, `MONTHLY` every N months on day D falling back to the last day, `YEARLY` with 29 February → 28 February), anchored at the start date or a change's `from_date`. Table tests from the spec's Recurrence list
- [ ] Domain: the schedule value. Ordered **terms**, each from a date, plus an optional end date. A term covers dates up to the next term's `from_date`. `OccurrencesBetween(from, to)` and `EndAfter(count)`. Table tests from the spec's Schedules list
- [ ] Domain: Occurrence states from the date and today in UTC (`UPCOMING`, `DUE` up to N days after the date, `OVERDUE` after that), with the settled states left for 03. N is `matching_window_days`: 5 by default, 0–31
- [ ] The `ScheduledTransaction` Decider (`scheduledtransaction.created`, `.changed`, `.updated`, `.deleted`), with one stream per Scheduled transaction (UUIDv7), a stored fold and the `scheduled_transactions` read model (RLS). Add it to `rebuildTargets()`
- [ ] Ports: a Ledger query for an Account (Household, kind, currency), plus the Category tree port Budgets already use
- [ ] Validation (`invalid-scheduled-transaction`):
  - `BLANK_NAME`, `ZERO_AMOUNT`, `INVALID_AMOUNT` (Account currency and its decimals), `INVALID_TOLERANCE`;
  - `NO_CATEGORY_OR_TRANSFER`, and `CATEGORY_AND_TRANSFER`, which is also returned for a `counterpart_account_id` until 02;
  - `DIRECTION_MISMATCH` (ADR-0004), `INVALID_RECURRENCE`, `END_BEFORE_START`, `END_AND_COUNT`;
  - plus `invalid-account`, `invalid-category` and `internal-category`.
- [ ] `occurrences` (1–999) turned into an end date when recorded
- [ ] A change is a whole new term from `from_date`. It re-anchors the recurrence and replaces later terms. Changing nothing records nothing. `SETTLED_OCCURRENCE` lives in the Decider now, even though nothing can be settled until 03
- [ ] Delete: a deleted Scheduled transaction isn't listed and reads as 404, and its fold row is kept, marked deleted. The `scheduled-transaction-settled` refusal is wired now and tested in 03
- [ ] The endpoints, with the Idempotency-Key on writes:
  - `createScheduledTransaction`, `changeScheduledTransaction`, `updateScheduledTransaction` (`end_date: null` removes the end), `deleteScheduledTransaction`;
  - `listScheduledTransactions` (cursor, by name, `account_id` filter), `getScheduledTransaction` (with `next_occurrence`);
  - `listScheduledTransactionOccurrences` (`from`, `until`, at most 24 months).
- [ ] The contract carries every field from the spec now, `counterpart_account_id`, `scheduled_match` and every reason included, so 02–05 change no shape
- [ ] HTTP tests: each validation reason, another Household's Account or Scheduled transaction (404), a change keeping earlier Occurrences, an end, a delete
- [ ] `docs/architecture/consistency.md`: Create, Change, Update and Delete Scheduled transaction rows
- [ ] `make generate` (ogen, Bruno), `make lint` and `make test-integration` pass
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
