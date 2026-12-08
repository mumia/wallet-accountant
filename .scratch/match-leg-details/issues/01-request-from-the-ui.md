# 01: The other leg's date, and whether a Match can be removed

**What to build:** two additive contract changes, released after `v0.16.0`:

1. `booking_date` on `MatchLeg`;
2. a per-row flag on `listAccountTransactions` saying whether the row's Match can be removed.

**Blocked by:** —

**Status:** open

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
