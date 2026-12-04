# 03: Matching, Skipping and the Match badge

**What to build:** suggested Matches between Occurrences and booked Transactions; confirm, confirm all and Unmatch; Skip and Unskip; the deferred unmatch on reversal; the Household-wide Occurrences list; and the `scheduled_match` badge on Transactions. Spec: `../spec.md`, "Matching", "Views and commands" and "Contract".

**Blocked by:** 02

**Status:** resolved

- [x] Decider events: `occurrence.matched`, `occurrence.unmatched` (`USER` or `REVERSED`), `occurrence.skipped` and `occurrence.unskipped`, plus the `occurrence_settlements` read model (RLS, indexed on `(household_id, scheduled_transaction_id, date)`, unique on `transaction_id` where `MATCHED`). States now include `MATCHED` and `SKIPPED`
- [x] Settled Occurrences now enforce `SETTLED_OCCURRENCE` on changes and end dates, and `scheduled-transaction-settled` on delete. A delete is refused once anything was ever settled, even if it was undone
- [x] A Ledger query port for candidates:
  - booked Transactions on the Account (and, for a Scheduled Transfer, legs on the Counterpart Account naming the Account);
  - in a Transaction-date range;
  - not reversed, and not a reversal.
- [x] Candidate rules: the sign, `amount ± tolerance`, ±N days, and the same Category or the same Party (trimmed, case-insensitive). For a Scheduled Transfer, a leg naming the Counterpart Account, or the opposite leg on it. A Transaction already in `occurrence_settlements` is left out
- [x] Suggestions are worked out when read: pairs ranked by date distance, then amount distance, then Transaction ID, and taken greedily so no candidate is used twice
- [x] `matchOccurrence` / `unmatchOccurrence`, and `skipOccurrence` / `unskipOccurrence`. The `invalid-occurrence-match` reasons are `NOT_A_CANDIDATE`, `TRANSACTION_ALREADY_MATCHED` (also on a unique-index conflict) and `OCCURRENCE_SETTLED`. `NO_SUCH_OCCURRENCE` is returned for a date the schedule doesn't produce. Closed months don't matter
- [x] `confirmOccurrenceMatches`: at most 100 items, each in its own database transaction, with an outcome per item
- [x] `listOccurrences` (`OVERDUE`, `DUE`, and `UPCOMING` up to `until`, default today + 30 days, at most 12 months), each Occurrence with its `suggestion`. `listScheduledTransactionOccurrences` also gets `suggestion` and `transaction_id`
- [x] A forwarding handler, `planning.occurrence-unmatch`, on `transaction.reversed`, listed in `wiring.handlers()`. The Ledger publishes a decoder for the event (as `TransactionRecordedIn`), so Planning never decodes Ledger events
- [x] The badge: a Ledger port, `TransactionAnnotations`, implemented in wiring from `occurrence_settlements`, fills `scheduled_match` on the Ledger's Transaction reads (`listAccountTransactions` and the single Transaction read)
- [x] Tests: the spec's Matching and "Skip and delete" lists, including two Occurrences competing for one Transaction, a concurrent double confirm, and a reversal unmatching once the worker catches up
- [x] `docs/architecture/consistency.md`: rows for Match, Unmatch, Skip, Unskip and confirm all. Reverse Transaction gets the deferred unmatch
- [x] `make generate`, `make lint` and `make test-integration` pass
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-04, implementation notes:
  - Domain (`internal/planning/domain/matching.go`): `Expected.Accepts` holds the candidate rules, and `Suggest` pairs Occurrences with candidates greedily (date distance, amount distance, Transaction ID). The Decider takes `MatchOccurrence` (the Transaction's booked Postings and whether it is Matched elsewhere, read by the app), `UnmatchOccurrence`, `SkipOccurrence` and `UnskipOccurrence`. Ticket 01 had already put in the `SETTLED_OCCURRENCE` and delete checks; they're now tested through the real events.
  - Storage: migration `000036_occurrence_settlements`, written by the fold store's `Save`, so a rebuild rewrites it. A unique-index violation on `occurrence_settlements_transaction_key` becomes `TRANSACTION_ALREADY_MATCHED`.
  - Ledger: `TransactionReversedIn` (published), `Transactions.Booked` (the candidates read, in the caller's transaction), and the `TransactionAnnotations` port, a new `NewTransactions` argument, which fills `scheduled_match` in `List` and `detail` (change, reverse and record cash).
  - Wiring: `planningLedger.BookedTransactions`, `ledgerPlanning` (the badge, from `planningapp.OccurrenceMatches`) and the `planning.occurrence-unmatch` handler.
  - `apitest.EventActors` now reads an event with no actor (one a handler recorded) as an empty actor.
- Read this way while building it (also in a comment on the spec):
  - `AccountTransaction` gets `scheduled_match` too, since `listAccountTransactions` returns it, not `Transaction`.
  - `invalid-occurrence-match` is 409 for `OCCURRENCE_SETTLED` and `TRANSACTION_ALREADY_MATCHED`, and 422 for `NOT_A_CANDIDATE` and `NO_SUCH_OCCURRENCE`. Skip and Unskip use the same problem.
  - PUT match and skip return the Occurrence (200). DELETE match and skip return 204 and are idempotent. Matching again to the same Transaction, or Skipping again, records nothing.
  - Confirm all reports `outcome`: `MATCHED`, `NOT_FOUND` or the refusal's reason.
  - Suggestions are worked out over every unsettled Occurrence of the Household, from each start date up to today + 31 days (the widest window), so both lists agree.
  - `listOccurrences` refuses an `until` before today (400).
