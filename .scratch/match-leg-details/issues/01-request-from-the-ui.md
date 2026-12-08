# 01: The other leg's date, and whether a Match can be removed

**What to build:** two additive contract changes, released after `v0.16.0`:

1. `booking_date` on `MatchLeg`;
2. a per-row flag on `listAccountTransactions` saying whether the row's Match can be removed.

**Blocked by:** —

**Status:** resolved

**Asked by:** wallet-accountant-ui, while grilling its standalone-match spec (`../wallet-accountant-ui/.scratch/standalone-match/spec.md`, "Contract"). The UI's tickets 04 (Matched badge), 05 (Unmatch) and 08 (smoke test) wait for the release that carries this. Decided by grilling on 2026-12-08.

## 1. `booking_date` on `MatchLeg`

**What:** each `MatchLeg` in a `Match` (`getMatch`, and the body `matchTransferLegs` answers) gains a required `booking_date` (date): the leg's Transaction's booking date.

**Why:** the UI shows a **Matched** badge on a Matched leg, linking to the other leg highlighted on its Account. The Transactions list shows one booking month at a time, so the link needs that month. `getMatch` gives the other leg's `transaction_id` and `account_id` only, and no operation returns a single Transaction. A Transfer that left on 31 March and arrived on 2 April would otherwise open the wrong month.

## 2. Whether a row's Match can be removed

**What:** each row of `listAccountTransactions` gains an optional boolean, provisionally `match_inseparable` (name it as fits the glossary): **true** exactly when `unmatchTransferLegs` on the row's `match_id` would answer 409 `/problems/match-inseparable`, that is:

- one of the Match's legs has `created_by_transfer: true`, or
- both legs are on `CASH` Accounts.

False or absent when the row has no `match_id`. It must be true on **both** legs of such a Match, including the bank leg, whose own row doesn't carry `created_by_transfer`.

**Why:** the UI shows Unmatch turned off, with the reason, on inseparable legs, instead of offering it and failing. From the bank leg it can only predict this today by finding the other leg in the cash Account's list. The rule is the backend's, so the backend should say it. The UI keeps handling the 409 for races.

## Not asked

- Why a Match was removed (`reversed` or `user`).
- Per-leg Match suggestions.

## Both are additive

Nothing the UI reads or sends today changes shape or meaning.

## Decisions (grilled 2026-12-08)

1. **`booking_date` is looked up when the Match is read**, not recorded. `getMatch` and `matchTransferLegs` join each leg's Account Posting for its booking date (a booking date never changes; corrections reverse). The API's leg shape is its own (`MatchDetail` legs with a `BookingDate`); `domain.MatchLeg`, the `MatchConfirmed` payload and the Match fold stay as they are.
2. **The flag is `match_inseparable`**, the word of `/problems/match-inseparable` and `ErrMatchInseparable`.
3. **Present exactly when `match_id` is**, true or false; absent otherwise.
4. **On `AccountTransaction` and `Transaction`**, so every row shape that carries `match_id` carries it. Not on `Match`.
5. **The list computes it in SQL**: left-join the other leg (same `match_id`, other id) and both Accounts' `kind`. An integration test asserts parity with `unmatchTransferLegs` for each case (Accept-created cash leg, manual bank ↔ cash, cash ↔ cash, bank ↔ bank): the flag is true exactly when Unmatch answers 409.
6. **The single-Transaction responses** (`recordCashTransaction`, `changeTransaction`, `reverseTransaction`) compute it with `Transactions.inseparable` itself, so the SQL in the list is the rule's only copy, and the parity test guards it.
7. **Glossary**: add **Inseparable** to `internal/ledger/CONTEXT.md` under Transfers, after **In transit**.
8. **One PR, released as `v0.17.0`**: OpenAPI, ogen regeneration, Bruno examples (`getMatch`, `listAccountTransactions`), integration tests; then close this issue noting the release, which unblocks the UI's tickets 04, 05 and 08.

## Comments

2026-12-08, done: built in #93 and released as `v0.17.0`, tagged on `53eeca9` (the merge of #93). The UI's tickets 04, 05 and 08 can pin `v0.17.0`. Two departures from the decisions above: the single-Transaction seam is tested on `recordCashTransaction` (a cash ↔ cash Transfer answers its leg Matched), since `changeTransaction` refuses Transfer legs; and the Transactions on Occurrences carry `match_inseparable` too, from the list's SQL fragment, shared as `matchInseparableColumn` and `matchInseparableJoins`.
