# 03: Matching, Skipping and the Match badge

**What to build:** suggested Matches between Occurrences and booked Transactions; confirm, confirm all and Unmatch; Skip and Unskip; the deferred unmatch on reversal; the Household-wide Occurrences list; and the `scheduled_match` badge on Transactions. Spec: `../spec.md`, "Matching", "Views and commands" and "Contract".

**Blocked by:** 02

**Status:** ready-for-agent

- [ ] Decider events: `occurrence.matched`, `occurrence.unmatched` (`USER` or `REVERSED`), `occurrence.skipped` and `occurrence.unskipped`, plus the `occurrence_settlements` read model (RLS, indexed on `(household_id, scheduled_transaction_id, date)`, unique on `transaction_id` where `MATCHED`). States now include `MATCHED` and `SKIPPED`
- [ ] Settled Occurrences now enforce `SETTLED_OCCURRENCE` on changes and end dates, and `scheduled-transaction-settled` on delete. A delete is refused once anything was ever settled, even if it was undone
- [ ] A Ledger query port for candidates:
  - booked Transactions on the Account (and, for a Scheduled Transfer, legs on the Counterpart Account naming the Account);
  - in a Transaction-date range;
  - not reversed, and not a reversal.
- [ ] Candidate rules: the sign, `amount ± tolerance`, ±N days, and the same Category or the same Party (trimmed, case-insensitive). For a Scheduled Transfer, a leg naming the Counterpart Account, or the opposite leg on it. A Transaction already in `occurrence_settlements` is left out
- [ ] Suggestions are worked out when read: pairs ranked by date distance, then amount distance, then Transaction ID, and taken greedily so no candidate is used twice
- [ ] `matchOccurrence` / `unmatchOccurrence`, and `skipOccurrence` / `unskipOccurrence`. The `invalid-occurrence-match` reasons are `NOT_A_CANDIDATE`, `TRANSACTION_ALREADY_MATCHED` (also on a unique-index conflict) and `OCCURRENCE_SETTLED`. `NO_SUCH_OCCURRENCE` is returned for a date the schedule doesn't produce. Closed months don't matter
- [ ] `confirmOccurrenceMatches`: at most 100 items, each in its own database transaction, with an outcome per item
- [ ] `listOccurrences` (`OVERDUE`, `DUE`, and `UPCOMING` up to `until`, default today + 30 days, at most 12 months), each Occurrence with its `suggestion`. `listScheduledTransactionOccurrences` also gets `suggestion` and `transaction_id`
- [ ] A forwarding handler, `planning.occurrence-unmatch`, on `transaction.reversed`, listed in `wiring.handlers()`. The Ledger publishes a decoder for the event (as `TransactionRecordedIn`), so Planning never decodes Ledger events
- [ ] The badge: a Ledger port, `TransactionAnnotations`, implemented in wiring from `occurrence_settlements`, fills `scheduled_match` on the Ledger's Transaction reads (`listAccountTransactions` and the single Transaction read)
- [ ] Tests: the spec's Matching and "Skip and delete" lists, including two Occurrences competing for one Transaction, a concurrent double confirm, and a reversal unmatching once the worker catches up
- [ ] `docs/architecture/consistency.md`: rows for Match, Unmatch, Skip, Unskip and confirm all. Reverse Transaction gets the deferred unmatch
- [ ] `make generate`, `make lint` and `make test-integration` pass
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
