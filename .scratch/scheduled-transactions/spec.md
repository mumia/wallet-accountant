# Spec: Scheduled transactions, Matching and Forecasts

Status: ready-for-agent

A Household can say what it plans to spend per Category (Budgets, `v0.14.0`), but not *when* money is expected to arrive or leave, so it can't see where each Account's balance is heading or notice a payment that never came. This spec adds **Scheduled transactions**: money expected on known dates. Their **Occurrences** are Matched to the real Transactions when those are booked, Skipped when they won't happen, and fed into a 12-month **Forecast** per Account. This is the second of Planning's two specs. It is independent of Budgets (Q28). Its decisions were made with the user in the Budgets grilling on 2026-12-01 and 2026-12-02 (`budgets/spec.md`, "Further Notes", "For spec B"). Anything decided only while writing this spec is listed at the end of "Further Notes".

This spec covers only the backend. The last ticket writes a hand-off note for `../wallet-accountant-ui`. The contract change is **additive**.

## Problem Statement

A member knows the salary arrives around the 25th, rent leaves on the 1st and the car insurance is due every March. Wallet Accountant can't record any of that. So it can't:

- show whether the main Account will dip below zero before the next salary;
- show which expected payments have been seen on a statement and which haven't;
- tell the Household when an expected payment is late.

## Solution

- **A Scheduled transaction** is a template for money expected on known dates, on one Account. It names a Category (Income or Expense, ADR-0004's direction check), or a Counterpart Account, which makes it a **Scheduled Transfer**. It has an expected signed amount, an optional tolerance (exact by default), a recurrence and a start date, with an optional end date or number of Occurrences.
- **Recurrence:** one-off, every N weeks, every N months on day D (falling back to the month's last day), or yearly. There's no shifting to business days (Q16).
- **Occurrences** are worked out from the recurrence when read, never stored one by one. Only what happened to them is stored: **Matched** to a Transaction, or **Skipped**.
- **Matching** is suggested, and a member confirms it, against booked Transactions only. A candidate has:
  - the right direction;
  - an amount within the tolerance;
  - a date within ±N days;
  - the same Category or the same Party (for a Scheduled Transfer, the same Counterpart Account).

  The match is one-to-one, with a bulk "confirm all". A suggested Match already takes the Occurrence out of the Forecast. Unmatch exists, reversing the Transaction removes the Match, and closed months are fine (Q19, Q24).
- **Overdue Occurrences** stay in the Forecast, dated today, until they're Matched or Skipped (Q20). After N days, one **missing-payment Notification** is raised per overdue Occurrence, unread for every member (Q8, Q27).
- **Changes** apply from a date onward. A single Occurrence can only be Skipped. Ending a Scheduled transaction means setting an end date. Deleting it is allowed only if none of its Occurrences was ever Matched or Skipped (Q23).
- **The Forecast** is computed when read: a 12-month daily series per Account, plus the Household total over the Base-currency Accounts, with the lowest point marked and no warnings (Q21). It starts from the booked balance, with a note on the pending rows it leaves out (Q26).

## User Stories

1. As a member, I want to record that the salary arrives every month on the 25th, so that it shows up in the Forecast.
2. As a member, I want to record a yearly payment, such as car insurance every March, so that it isn't forgotten.
3. As a member, I want to record a payment that happens once, on a known date, so that a one-off bill is planned too.
4. As a member, I want to record something every N weeks, such as a fortnightly allowance, so that weekly rhythms are covered.
5. As a member, I want an Occurrence on the 31st to fall on a shorter month's last day, so that a month never loses its payment.
6. As a member, I want to give an expected amount a tolerance, so that a utility bill that varies a little still Matches.
7. As a member, I want to schedule a monthly Transfer from the bank to savings, so that both Accounts' Forecasts include it.
8. As a member, I want to stop a Scheduled transaction after a date or after a number of payments, so that a loan's last instalment ends it.
9. As a member, I want to change the amount from a date onward, so that a raise doesn't rewrite the months already paid.
10. As a member, I want to Skip one Occurrence, so that a month without the payment doesn't stay overdue.
11. As a member, I want to undo a Skip I made by mistake, so that the Occurrence is expected again.
12. As a member, I want to delete a Scheduled transaction I created by mistake, so that it doesn't clutter the list, as long as nothing was ever Matched or Skipped.
13. As a member, I want suggested Matches between Occurrences and booked Transactions, so that I don't have to find them myself.
14. As a member, I want to confirm all suggestions at once, so that a month's routine payments take one click.
15. As a member, I want to Unmatch a wrong Match, so that I can Match the right Transaction instead.
16. As a member, I want reversing a Transaction to remove its Match, so that a Match never points at undone money.
17. As a member, I want to see which Scheduled transaction a Transaction Matches, so that I know it was expected.
18. As a member, I want a list of upcoming, due and overdue Occurrences with their suggestions, so that I can work through them.
19. As a member, I want to be told when an expected payment is N days late, so that a missing salary or a failed direct debit doesn't go unnoticed.
20. As a member, I want a 12-month daily Forecast per Account, so that I can see where each balance is heading.
21. As a member, I want a Household total over the Base-currency Accounts, with its lowest point marked, so that I see the tightest day ahead.
22. As a member, I want to know how many pending rows the Forecast leaves out, so that I don't read it as complete when it isn't.

## Implementation Decisions

### Recurrence and Occurrences (one domain module)

- **A Recurrence** is a pure value: `ONCE`, `WEEKLY` (every N weeks, on the anchor's weekday), `MONTHLY` (every N months on day D, 1–31), or `YEARLY` (on the anchor's month and day). N is between 1 and 99 (`INVALID_RECURRENCE`). The anchor is the start date, or a change's `from_date`. A monthly D after the month's last day falls on the last day, and a yearly 29 February falls on 28 February in other years. `MONTHLY` with no D takes the anchor's day.
- **A schedule** is a pure value per Scheduled transaction: an ordered list of **terms**, each from a date, plus an optional end date. A term holds the amount, the tolerance, the Category or Counterpart Account, the Party and the recurrence. Each term produces the Occurrences dated from its `from_date` up to (but not including) the next term's `from_date`, and never after the end date. These functions are table-tested:
  - **`OccurrencesBetween(from, to)`**: every Occurrence date in the range, each with the term that produced it;
  - **`EndAfter(count)`**: the date of the `count`-th Occurrence, which turns a number of Occurrences into an end date.
- **An Occurrence is identified** by its Scheduled transaction and its date. Two terms never produce the same date, because a term ends where the next one starts.
- **States**, worked out when read. Today is the UTC date, as for cash Transactions. An Occurrence is:
  - `MATCHED` or `SKIPPED` when that is stored for it;
  - otherwise `UPCOMING` when it's dated after today;
  - `DUE` when it's dated from today back to N days ago;
  - `OVERDUE` when it's dated more than N days ago.

  N is the Scheduled transaction's `matching_window_days`, 5 by default, between 0 and 31.

### Scheduled transaction aggregate

- **`ScheduledTransaction`**, event-sourced in Planning (ADR-0011), has one stream per Scheduled transaction (a UUIDv7). Its events:
  - `scheduledtransaction.created`: name, Account, first term, matching window, end date;
  - `scheduledtransaction.changed`: a new term from a date;
  - `scheduledtransaction.updated`: name, matching window or end date;
  - `scheduledtransaction.deleted`;
  - `occurrence.matched` (date, Transaction ID), `occurrence.unmatched` (date, why: `USER` or `REVERSED`);
  - `occurrence.skipped`, `occurrence.unskipped` (date).
- **Who:** any member (ADR-0003). Every command reads the Account (and the Counterpart Account) through a Ledger query port, and the Category tree through the Ledger port Budgets already use.
- **Validation** (422 `/problems/invalid-scheduled-transaction` with a `reason`):
  - The Account must be the Household's (422 `/problems/invalid-account`, as elsewhere).
  - The name is trimmed and not blank (`BLANK_NAME`). Names don't have to be unique.
  - Exactly one of `category_id` and `counterpart_account_id` (`CATEGORY_AND_TRANSFER`, `NO_CATEGORY_OR_TRANSFER`).
  - The amount is non-zero (`ZERO_AMOUNT`), in the Account currency, with no more than its decimal places (`INVALID_AMOUNT`). The tolerance follows the same rules, and must be ≥ 0 (`INVALID_TOLERANCE`).
  - **Category:** it must be the Household's (`invalid-category`) and not Internal (`internal-category`). Its kind must agree with the amount's sign under ADR-0004 (`DIRECTION_MISMATCH`): Income takes money in, Expense money out.
  - **Scheduled Transfer** (Q18):
    - the Counterpart Account must be the Household's (`UNKNOWN_ACCOUNT`) and not the Account itself (`SAME_ACCOUNT`);
    - both Accounts must have the same currency (`CURRENCY_MISMATCH`);
    - neither may be a `LOAN` or `CRYPTO_WALLET` Account (`ACCOUNT_KIND_NOT_SUPPORTED`), as for Transfers.

    The same reason names are used as `invalid-transfer`'s.
  - **Recurrence:** an interval out of range, a D out of range, or a `from_date` before the start date (`INVALID_RECURRENCE`).
  - **End:** an end date before the start date (`END_BEFORE_START`), or both an end date and `occurrences` (`END_AND_COUNT`). `occurrences` must be 1–999 and is turned into an end date when recorded (`EndAfter`).
  - **The past is settled.** A change, or an end date, on or before the date of the latest Matched or Skipped Occurrence is refused (`SETTLED_OCCURRENCE`). So a Matched or Skipped Occurrence never moves, changes amount or disappears.
- **Changes** (`scheduledtransaction.changed`) give a whole new term from `from_date`. Its recurrence is anchored there, and it replaces every later term (Q23: "from a date onward"). Changing nothing records nothing. The name, the matching window and the end date aren't dated: `updated` changes them for the whole Scheduled transaction.
- **Deleting** is refused once any `occurrence.matched` or `occurrence.skipped` was ever recorded, even if it was later undone (409 `/problems/scheduled-transaction-settled`). A deleted Scheduled transaction is no longer listed and reads as 404. Its fold row is kept, marked deleted.
- **Read model:** `scheduled_transactions` (household, Account, Counterpart Account, name, the schedule as JSON, matching window, deleted) and `occurrence_settlements` (Scheduled transaction, date, `MATCHED` or `SKIPPED`, Transaction ID, plus the household). Both have RLS (ADR-0014). `occurrence_settlements` has a unique `(transaction_id)` where it's `MATCHED`, which keeps a Transaction from Matching two Occurrences. The model is a row per Match, not a column on the Occurrence, so partial payments can come later (Q19).

### Matching

- **Candidates** for an Occurrence are booked Transactions on its Account that are:
  - not reversed, and not a reversal;
  - not Matched to another Occurrence;
  - dated (Transaction date) within ±N days of the Occurrence;
  - of the same sign as the expected amount, and within `amount ± tolerance`;
  - for a Category Occurrence: in the same Category or, when the Scheduled transaction has a Party, with the same Party (trimmed, case-insensitive);
  - for a Scheduled Transfer: a Transfer leg on the Account naming the Counterpart Account, or on the Counterpart Account naming the Account with the opposite amount.

  Candidates are read through a new Ledger query port. Pending Imported transactions are never candidates.
- **Suggestions** are worked out when read, like Category suggestions (no projection). Every unsettled Occurrence in range is paired with at most one candidate, and no candidate is used twice:
  1. Pairs are ranked by date distance, then by amount distance, then by Transaction ID.
  2. They're taken greedily.
- **A suggested Match takes the Occurrence out of the Forecast** (Q19): the money is already in the booked balance.
- **Confirm** (`occurrence.matched`): the Transaction must still be a candidate when the request is made (`/problems/invalid-occurrence-match` with a `reason`: `NOT_A_CANDIDATE`, `TRANSACTION_ALREADY_MATCHED`, `OCCURRENCE_SETTLED`, `NO_SUCH_OCCURRENCE`). Any candidate can be confirmed, not only the suggested one. A closed month doesn't matter (Q24).
- **Confirm all:** the request lists the `(scheduled_transaction_id, date, transaction_id)` triples the member saw. Each one is confirmed in its own database transaction, and the response reports each one's outcome, so one stale suggestion doesn't block the rest.
- **Unmatch** (`occurrence.unmatched`, `USER`): the Occurrence goes back to its date-derived state.
- **Reversal:** a new forwarding handler, `planning.occurrence-unmatch`, on the Ledger's `transaction.reversed` event, records `occurrence.unmatched` (`REVERSED`) for the Occurrence Matched to the reversed Transaction, if there is one. This is deferred, as Budget actuals are (ADR-0013). The Ledger never refers to a Scheduled transaction. For a Transfer, reversing either leg removes the Match only when it is the Matched leg. A Matched pair of legs is reversed together, so this covers both.
- **The Match badge on Transactions:** `Transaction` gets an optional `scheduled_match: { scheduled_transaction_id, name, occurrence_date }`. The Ledger's Transaction reads get it through a port the Ledger defines (`TransactionAnnotations`), which wiring implements from Planning's `occurrence_settlements`. So the Ledger depends on its own port, never on Planning.

### Missing-payment Notifications

- **A worker sweep, `planning.missing-payments`**, runs in the `worker` run mode (ADR-0009) when it starts and then every hour. It is the codebase's first time-driven work: ADR-0029 records it (ticket 06).
  1. For each Household (instance scope lists them), in that Household's scope, it finds the `OVERDUE` Occurrences that have no suggested Match.
  2. It raises a `MISSING_PAYMENT` Notification for each one through the Households `NotificationRaiser`.
- **One per Occurrence:** the Notification's stream ID is a name-based UUID (v5) of the Scheduled transaction's ID and the Occurrence date, like `BudgetStreamID`. A second raise hits `ErrNotificationAlreadyRaised` and is ignored. Unmatching or Unskipping later never raises a second one.
- **Only Occurrences dated on or after the day their term was recorded** raise one. Creating a Scheduled transaction with a start date in the past, or changing it from a past date, doesn't flood the Household with Notifications for history.
- **Its fields:** `scheduled_transaction_id`, `account_id`, `occurrence_date`, `expected_amount` and `name`, added to the `Notification` schema for that kind.

### Forecast

- **Computed when read** (Q21). For each Account:
  - It starts from today's booked balance (`Account.balance`) (Q26).
  - It has one point per day, from today to the same day 12 months later.
  - Each unsettled Occurrence with no suggested Match adds its expected amount on its date. `DUE` and `OVERDUE` ones add it today (Q20).
  - A Scheduled Transfer subtracts on its Account and adds on its Counterpart Account.
- **The tolerance doesn't widen the Forecast:** it uses the expected amount.
- **An Account awaiting its first Statement import** has no balance, so it's listed with `balance` absent and no series.
- **The Household total** adds up every Base-currency Account's series day by day. Accounts in other currencies are named in `not_converted`. Every Account kind counts, loans and credit cards included, with their own sign.
- **Lowest point:** the first day with the lowest balance, per Account and for the total.
- **Pending note:** per Account, the count and the money in and out of its pending Imported transactions, read through a new Ingestion query port (Q26).
- **No warnings** (Q21), and no Budget remainder (Q9, a later candidate).

### Views and commands

All paths are under `/households/{household_id}`.

- **Scheduled transactions:**
  - `GET …/scheduled-transactions` (cursor-paginated, by name, `account_id` filter);
  - `GET …/scheduled-transactions/{id}`, returning `{ scheduled_transaction_id, name, account_id, matching_window_days, end_date?, terms: [{ from_date, amount, tolerance, category_id? | counterpart_account_id?, party?, recurrence }], next_occurrence? }`.
- **Occurrences:**
  - `GET …/occurrences?until=` lists every `OVERDUE` and `DUE` Occurrence, and the `UPCOMING` ones up to `until` (default today + 30 days, at most 12 months ahead). Each has `{ scheduled_transaction_id, name, account_id, counterpart_account_id?, date, expected_amount, tolerance, state, suggestion?: Transaction }` (`counterpart_account_id` added in ticket 02, see "Comments"), sorted by date, then name.
  - `GET …/scheduled-transactions/{id}/occurrences?from=&until=` lists one Scheduled transaction's Occurrences in every state, `MATCHED` ones with their `transaction_id`. The range is at most 24 months.
- **Forecast:** `GET …/forecast` returns `{ from, until, currency, total: { series: [{ date, balance }], lowest: { date, balance } }, accounts: [{ account_id, currency, balance?, series, lowest, pending: { count, money_in, money_out } }], not_converted: [account_id] }`.

### Contract

Every addition below goes into `api/openapi.yaml` in the ticket that builds it. None of them may change shape without a comment on this spec. Amounts use the existing `Money` schema. Writes take an Idempotency-Key, as other commands do.

- `createScheduledTransaction`: `POST …/scheduled-transactions`, with `{ name, account_id, category_id? | counterpart_account_id?, party?, amount, tolerance?, recurrence: { kind, interval?, day_of_month? }, start_date, end_date? | occurrences?, matching_window_days? }`. Returns 201.
- `changeScheduledTransaction`: `POST …/scheduled-transactions/{id}/changes`, with `{ from_date, amount, tolerance?, category_id? | counterpart_account_id?, party?, recurrence }`. Returns 200.
- `updateScheduledTransaction`: `PATCH …/scheduled-transactions/{id}`, with `{ name?, matching_window_days?, end_date? }`. A `null` `end_date` removes the end.
- `deleteScheduledTransaction`: `DELETE …/scheduled-transactions/{id}`. Returns 204.
- `matchOccurrence`: `PUT …/scheduled-transactions/{id}/occurrences/{date}/match`, with `{ transaction_id }`. `unmatchOccurrence` is the `DELETE` on the same path.
- `skipOccurrence`: `PUT …/scheduled-transactions/{id}/occurrences/{date}/skip`. `unskipOccurrence` is the `DELETE` on the same path.
- `confirmOccurrenceMatches`: `POST …/occurrence-matches`, with `{ items: [{ scheduled_transaction_id, date, transaction_id }] }` (at most 100). Returns 200 with an outcome per item.
- `listScheduledTransactions`, `getScheduledTransaction`, `listOccurrences`, `listScheduledTransactionOccurrences` and `getForecast`, as under "Views and commands".
- **`Transaction`** gets the optional `scheduled_match`. **`Notification`** gets the `MISSING_PAYMENT` kind and its fields.
- **New problem types:**
  - `invalid-scheduled-transaction`, with the reasons above;
  - `invalid-occurrence-match`;
  - `scheduled-transaction-settled`.
- **Version:** additive only. The merge commit of ticket 05 is tagged **`v0.15.0`**.

### Database

New migrations after `000034_budget_actual_postings`, each table with RLS like every other (ADR-0014):
- the `ScheduledTransaction` folds, `scheduled_transactions` and `occurrence_settlements` (indexed on `(household_id, scheduled_transaction_id, date)`, unique on `transaction_id` where `MATCHED`).

### Documentation

Ticket 06:
- **`internal/planning/CONTEXT.md`:**
  - **Scheduled transaction** reshaped: a Category or a Counterpart Account, terms from a date, an end;
  - new entries **Occurrence** (`_Avoid_: instance, installment`), **Skipped** (`_Avoid_: cancelled, ignored`), **Scheduled Transfer** (`_Avoid_: standing order, recurring transfer`) and **Overdue** (`_Avoid_: late, missed`);
  - **Forecast**: per Account and the Household total, from the booked balance.
- **`internal/sharedkernel/CONTEXT.md`:** check Match's "a Scheduled transaction occurrence and the real transaction" against the code. Planning owns these Matches, as the Ledger owns Transfer Matches.
- **`docs/architecture/consistency.md`:** rows for each command above, the deferred unmatch on Reverse Transaction, and the sweep.
- **`CONTEXT-MAP.md`:**
  - Ledger → Planning: `transaction.reversed`;
  - Planning ← Ledger, Ingestion (immediate): candidates, Accounts and balances, and pending rows;
  - Ledger ← Planning (immediate, through the Ledger's own `TransactionAnnotations` port): the Match badge;
  - replace "Ledger events will also update Forecasts and trigger Match suggestions" with what was built: both are computed when read.
- **ADR-0029:** time-driven work runs as an hourly worker sweep, idempotent through name-based stream IDs.

### Delivery

- **Tickets:**
  - 01: recurrence and schedule module; create, get, list, change, update, delete (Category only); per-schedule Occurrences list with date-derived states;
  - 02: Scheduled Transfers;
  - 03: Matching: candidates port, suggestions in both Occurrence lists, confirm, confirm all, Unmatch, Skip, Unskip, the reversal handler and the `scheduled_match` badge;
  - 04: Forecast, with the pending note;
  - 05: missing-payment sweep and Notification, tagged `v0.15.0`;
  - 06: glossary, consistency, context map and ADR-0029;
  - 07: UI hand-off note.
- **Order:** 01 → 02 → 03 → 04 → 05 → 06. 07 after 05. 04 needs 03, because a suggested Match takes an Occurrence out of the Forecast.

## Testing Decisions

- **What a good test checks:** behaviour through the public interface:
  - domain table tests for recurrences and schedules;
  - Decider tests for `ScheduledTransaction` (`decidertest`);
  - handler tests feeding events;
  - HTTP integration tests (`apitest`, testcontainers PostgreSQL), with ogen validating every response against the contract.
- **Recurrence:**
  - monthly on the 31st through February (in a leap year and in other years) and April;
  - every 2 months from a mid-month anchor;
  - every 2 weeks;
  - yearly on 29 February;
  - `ONCE`;
  - an end date that falls between Occurrences;
  - `EndAfter(12)`.
- **Schedules:**
  - a change from a date replaces the later terms and keeps the earlier Occurrences;
  - a change re-anchors the recurrence;
  - a change or an end on or before a settled Occurrence is refused.
- **States:**
  - `DUE` against `OVERDUE` on day N and day N+1;
  - a window of 0.
- **Matching:**
  - each candidate rule, failing on its own;
  - the same Party under a different Category;
  - a Transfer leg on either Account;
  - a reversed Transaction and a reversal are never candidates;
  - two Occurrences competing for one Transaction (greedy by date distance);
  - confirming a non-suggested candidate;
  - a Transaction already Matched elsewhere (409 through the unique index, under concurrency);
  - confirm all with one stale item;
  - a closed month;
  - reversing a Matched Transaction unmatches it after the worker catches up;
  - the badge on `listAccountTransactions`.
- **Skip and delete:**
  - Skip, then Unskip;
  - delete refused after a Skip that was undone;
  - delete allowed when nothing was ever settled.
- **Forecast:**
  - a starting balance plus upcoming Occurrences;
  - an overdue one dated today;
  - a suggested one left out;
  - a Scheduled Transfer moving both Accounts;
  - the total over Base-currency Accounts only, with others in `not_converted`;
  - the lowest point (the first of equal lows);
  - an Account awaiting its first import;
  - the pending note.
- **Sweep:**
  - one Notification per overdue Occurrence, none for a suggested one, none for history before the term was recorded;
  - running the sweep twice raises nothing new;
  - a Household's sweep sees only its own rows (RLS).
- **Prior art:** `notifications_integration_test.go` for a forwarding handler end to end, the Budget Decider and plan table tests, and the Category suggestion reads in `listImportedTransactions` for suggestions worked out when read.

## Out of Scope

- **Changing a single Occurrence** (its amount or date): a later candidate. A single Occurrence can only be Skipped (Q23).
- **Partial payments** (one Occurrence, several Transactions): a later candidate. The settlement rows leave room for it (Q19).
- **The Budget remainder in the Household Forecast** (Q9): a later candidate.
- **Shifting to business days** (Q16), and a Household time zone. "Today" is the UTC date, as elsewhere.
- **Matching against pending Imported transactions**: booked only (Q19).
- **Scheduled Transfers with loan or crypto wallet Accounts**: they wait for that feature, as Transfers do.
- **Converting foreign-currency Accounts** into the Household total: they wait for foreign-currency rows (ADR-0002).
- **Forecast warnings**, such as a balance below zero (Q21).
- **Automatic confirmation** of suggested Matches: a member always confirms (Q19).
- **The UI.** Ticket 07 writes the hand-off note.

## Further Notes

- **Decided in the Budgets grilling on 2026-12-01 and 2026-12-02**, under "For spec B" in `budgets/spec.md`:
  - the recurrences (Q16);
  - an expected amount with an optional tolerance (Q17);
  - Scheduled Transfers (Q18);
  - suggested Matching against booked Transactions, confirm all, out of the Forecast once suggested, and one-to-one (Q19, Q24);
  - overdue Occurrences dated today (Q20);
  - the Forecast's shape (Q21) and its start from the booked balance (Q26);
  - changes from a date, Skip, ending, and deleting (Q23);
  - the UI reads (Q25);
  - the missing-payment Notification (Q8, Q27);
  - independence from Budgets (Q28), and one spec (Q29).
- **Decided while writing this spec**, not discussed separately; challenge them in a comment:
  - **A `name`** on every Scheduled transaction, and an optional **Party** used for matching. The grilling's "same Party" needs one to compare against.
  - **The amount is signed** (positive is money in), as on `Transaction`, rather than a direction field.
  - **Terms:** a change gives a whole new term from a date, re-anchors the recurrence, and replaces every later term. The name, the window and the end date aren't dated.
  - **`occurrences`** is turned into an end date when recorded, so a later change of recurrence can change how many Occurrences there are.
  - **A change or an end on or before a settled Occurrence is refused**, so settled Occurrences never move.
  - **`DUE` and `OVERDUE`:** `DUE` lasts N days after the date, and `OVERDUE` starts with the Notification. Both are dated today in the Forecast.
  - **Unskip**, so a mistaken Skip can be undone. Deleting still counts a Skip that was undone.
  - **Suggestions are worked out when read**, greedily by date distance, and any candidate can be confirmed. Confirm all reports per item.
  - **Planning owns Occurrence Matches**, in `occurrence_settlements`, and the Ledger's `TransactionAnnotations` port brings the badge. The context map's "Ledger events will … trigger Match suggestions" is replaced.
  - **The missing-payment Notification:**
    - it's raised by an hourly worker sweep (new: ADR-0029);
    - it skips Occurrences with a suggested Match;
    - it skips Occurrences dated before their term was recorded;
    - it's never raised twice for one Occurrence.
  - **Forecast details:** it uses the expected amount, not the tolerance. Every Account kind counts in the total. An Account awaiting its first import has no series. The lowest point is the first of equal lows.
  - **The problem types, their reasons, the limits** (an interval of 1–99, `occurrences` 1–999, a window of 0–31, confirm all ≤ 100, ranges ≤ 12 or 24 months), and **the URL shapes**.
  - **The folder name** `scheduled-transactions/`.

## Comments

### 2026-12-04, ticket 02

- **`Occurrence` gets an optional `counterpart_account_id`.** Ticket 02 asks for the Occurrences list to show the Counterpart Account, but "Views and commands" gave an Occurrence no field for it. Decided with the user on 2026-12-04: the field is added (additive). It is the Counterpart Account of the term that produced the Occurrence, so a Scheduled transaction changed from a Category to a Transfer names it only on the Occurrences from the change on.
- **Read this way while building it**; challenge any of them here:
  - **Listed under its Counterpart Account** means the Counterpart Account of the latest term. A Scheduled transaction that was a Transfer and was changed to a Category from a date is no longer listed under its old Counterpart Account, even though its earlier Occurrences move money there.
  - **The order of the checks** follows `invalid-transfer`'s: `CATEGORY_AND_TRANSFER` first, without reading either; then the amount and tolerance; then `UNKNOWN_ACCOUNT` (read through the Ledger port), `SAME_ACCOUNT`, `CURRENCY_MISMATCH` and `ACCOUNT_KIND_NOT_SUPPORTED`.
  - **A Category Scheduled transaction on a loan or crypto wallet Account is allowed.** Only a Scheduled Transfer checks the Account kinds, as only Transfers do.

### 2026-12-04, ticket 03

- **`AccountTransaction` gets the optional `scheduled_match` too.** The spec gives it to `Transaction`, but `listAccountTransactions`, where the badge is tested, returns `AccountTransaction`. Additive.
- **Read this way while building it**; challenge any of them here:
  - **Statuses of `invalid-occurrence-match`:** 409 for `OCCURRENCE_SETTLED` and `TRANSACTION_ALREADY_MATCHED` (the current state conflicts, as "409 through the unique index" in the tests), 422 for `NOT_A_CANDIDATE` and `NO_SUCH_OCCURRENCE`. Skip and Unskip use the same problem type for their refusals.
  - **Responses:** PUT match and skip return the Occurrence (200). DELETE match and skip return 204 and do nothing on an Occurrence that isn't Matched or Skipped, as `clearBudgetOverride` does. Matching again to the same Transaction, or Skipping again, records nothing.
  - **Confirm all** answers `{ items: [{ scheduled_transaction_id, date, transaction_id, outcome }] }`, in the order given. `outcome` is `MATCHED`, `NOT_FOUND` (the Scheduled transaction isn't the Household's or was deleted), or the reason Match would give. An empty list is 400 (`minItems: 1`).
  - **Which Occurrences compete for suggestions:** every unsettled Occurrence of the Household, from each start date up to today + 31 days (the widest window, since booked Transactions aren't dated after today). So both Occurrence lists, and later the Forecast and the sweep, suggest the same.
  - **`until` before today** on `listOccurrences` is 400.

### 2026-12-04, ticket 04

- **`AccountForecast.lowest` is optional.** "Views and commands" gives every Account a `lowest`, but an Account awaiting its first Statement import has no series, so it has no lowest point either. It is absent there, with `series` an empty array.
- **Read this way while building it**; challenge any of them here:
  - **Every balance is a `Money`**: the series points (`{ date, balance: Money }`), `lowest`, the Account's `balance` and the pending note's `money_in` and `money_out` (both positive, as in `MoneyFlow`), per "Amounts use the existing `Money` schema".
  - **`total` is always there.** With no Base-currency Account that has a balance, it is zero every day and its lowest point is today.
  - **`accounts` lists every Account, in the order they were added**, Base currency or not. An Account in another currency keeps its own series in its own currency and is also named in `not_converted`.
  - **The pending note counts `pending` rows only.** Suspected duplicates aren't pending yet: a member must Keep or Discard them first.
  - **Occurrences dated after `until` don't count**, and `OVERDUE` ones from any date before today all land today.
  - **A Scheduled Transfer whose Counterpart Account has no balance yet** still moves its own Account.
  - **The operation's tag is a new `Forecast`.**

### 2026-12-04, ticket 05

- **`Notification.notification_id`'s description** said "(UUIDv7)". A `MISSING_PAYMENT` one's ID is a UUIDv5 of its Occurrence, so the description now says so. The shape is unchanged.
- **Read this way while building it**; challenge any of them here:
  - **The Notifications list is ordered by `raised_at`, then ID**, newest first. It was ordered by ID alone, which only worked while every ID was a UUIDv7. Migration `000037` adds the new columns and rebuilds the list's index on `(household_id, raised_at DESC, notification_id DESC)`.
  - **"Households in instance scope"** are those with a member, read from `user_households`, the only Household table instance scope can see. A Household with no member has nobody to notify.
  - **The worker opens a `wa_app` pool** for its sweeps, beside its `wa_event_store_reader` one for forwarding: a sweep has no event whose Household forwarding would scope it to. Every container already gets `WA_DATABASE_URL`.
  - **`expected_amount` is the term's signed amount** (negative is money out), in the Account's currency, and `name` is the Scheduled transaction's name when the Notification was raised, so renaming it later doesn't change the Notification.
  - **A suggested Match is judged at the sweep**: an Overdue Occurrence that has a suggestion then raises nothing, and raises its Notification at a later sweep if the suggestion goes away (for example, the Transaction is Matched to another Occurrence).
  - **The test harness's worker runs no sweep** unless a test asks for it (`apitest.WithSweepInterval`); tests sweep when they choose (`App.SweepMissingPayments`), so the counts they assert are deterministic.

### 2026-12-04, ticket 06

- **"A Matched pair of legs is reversed together"** (Matching, "Reversal") doesn't hold for every Transfer. The Ledger reverses the other leg too only when it is the cash leg an Accept as Transfer recorded, or for cash ↔ cash (ADR-0026). Between two statement Accounts, the other leg is unmatched and stays In transit. So an Occurrence Matched to that other leg stays Matched to a leg that is now In transit. The code does what "reversing either leg removes the Match only when it is the Matched leg" says; only the closing sentence is wrong. `docs/architecture/consistency.md` now says so. Whether such an Occurrence should be Unmatched too is a question for a later spec.
- **Matches in the shared kernel:** only Transfer Matches (Ledger) and Occurrence Matches (Planning) are built. The glossary now says who owns each, and that the Imported ↔ manually entered and Household-transfer Matches aren't built yet.
