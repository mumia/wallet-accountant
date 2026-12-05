# Spec: Matching and Unmatching Transfer legs directly

Status: ready-for-agent

Transfers (ADR-0026, `cash-accounts-and-transfers/`, `statement-transfers/`) record two **Transfer legs** linked by a **Match**. Today a Match is only confirmed by an Accept (alone, Matched to a leg, or paired with a pending row) or by a cash ↔ cash entry. It is only removed by reversing a leg. This spec adds two commands on the Match itself: **Match Transfer legs**, which links two In transit legs directly, and **Unmatch Transfer legs**, which removes a Match without reversing anything. It was decided with the user on 2026-12-05 and is item 2 of "To specify" in `next-steps.md`.

This spec covers only the backend. The last ticket writes a hand-off note for `../wallet-accountant-ui`. The contract change is additive.

## Problem Statement

Two legs of one Transfer can end up booked but unlinked, both In transit. Two common ways this happens: the two rows were Accepted as legs separately and never paired, or one leg of a Matched pair was reversed and Accepted again. The only fix today is to reverse one leg and Accept it again, and that only works while that leg's month is open. Money that left one Account on 31 March and arrived on 2 April can't be linked once March is closed, even though a Match changes no amount, description or Posting (ADR-0024 amendment).

A **wrong** Match can't be fixed in a closed month at all. Say two −500 transfers in one week are paired the wrong way round. Undoing that means reversing a leg, and a closed month refuses the reversal.

## Solution

**Match Transfer legs.** A member names two In transit legs. If they name each other's Account and have exactly opposite amounts in one currency, they are Matched. Any combination works: bank, credit card, or a manual cash leg. There is no date window, and it works in any month, closed or not yet open included. Sending a pair that is already Matched to each other again returns the existing Match.

**Unmatch Transfer legs.** A member removes a Match. Both legs go back to In transit. Nothing is reversed or booked, and the legs' Imported transactions stay Accepted. It works in closed months. It is refused when the two legs are **inseparable**, meaning reversing one would reverse the other: an automatic cash leg recorded by an Accept as Transfer, or a cash ↔ cash Transfer. Reversing stays the fix for those.

**Finding the other leg** uses the existing `listTransactions?in_transit=true` per Account. There's no new suggestions read.

## User Stories

1. As a member, I want to Match two In transit legs of one Transfer directly, so that a Transfer whose two sides were Accepted separately is complete.
2. As a member, I want to Match a leg booked in a closed month, so that money that crossed a month end can be linked after the first month is closed.
3. As a member, I want to Match a manual cash leg to a bank or card leg, so that cash I recorded by hand is linked to its statement row.
4. As a member, I want to Match legs whose dates are far apart, so that a delayed transfer can still be linked.
5. As a member, I want a refused Match to say which leg is the problem and why (not a Transfer leg, already Matched or reversed, or not the other side), so that I can pick the right one.
6. As a member, I want repeating a Match I already made to succeed without changing anything, so that a double click or a retried request is harmless.
7. As a member, I want to Unmatch a wrong pairing, even in a closed month, so that I can Match each leg to its real other side.
8. As a member, I want Unmatch refused for a cash leg that only exists because of the other leg, so that no automatic cash leg is left on its own.

## Implementation Decisions

### Contract

Ticket 01 writes these into `api/openapi.yaml`. Every other ticket implements part of them and must not change the contract without a comment on this spec.

**New operations** (tag `Transactions`, beside `getMatch`):

- **`matchTransferLegs`**: `POST /households/{household_id}/matches`.
  - Body **`TransferLegsMatching`**: `{ transaction_ids: uuid[] }`, required, `minItems: 2`, `maxItems: 2`. Any other count gets 400.
  - **201** `Match` with a `Location` header (`/households/{household_id}/matches/{match_id}`) for a new Match.
  - **200** `Match` (the existing one) when the two legs are already Matched to each other. Nothing is recorded.
  - **422** `TransferRefused` (`/problems/invalid-transfer`), with the reasons below.
  - 401, and `default` Problem, as usual.
  - The description says: any two In transit Transfer legs that name each other's Account with exactly opposite amounts in one currency; no date window; any month, closed included; the caller is `confirmed_by`; legs are found with `listTransactions?in_transit=true`.
- **`unmatchTransferLegs`**: `DELETE /households/{household_id}/matches/{match_id}`.
  - **204** on success.
  - **404** for an unknown Match, another Household's, or one already removed, as `getMatch`.
  - **409** with the new problem type **`/problems/match-inseparable`** (title "Match can't be removed") when one leg is a cash leg created by an Accept as Transfer, or both legs are on cash Accounts. The description points to reversing a leg instead.
  - The description says: both legs go back to In transit; nothing is reversed or booked; Imported transactions stay Accepted; allowed in closed months; Occurrence Matches on either leg are untouched.

**Changed schemas:**

- **`TransferProblem`** gains an optional **`transaction_id`** (uuid): the leg a Match refusal is about, for `NOT_A_TRANSFER_LEG` and `LEG_NOT_IN_TRANSIT`. The description is updated.
- **`TransferProblem.reason`** gains:
  - **`NOT_A_TRANSFER_LEG`**: the ID isn't one of the Household's Transactions, or it is one but not a Transfer leg (a Transaction with a Category, the Opening balance Transaction, a reversal).
  - **`LEG_NOT_IN_TRANSIT`**: the leg is already Matched (to another leg), or reversed.
  - `NOT_A_MATCHING_LEG` keeps its meaning and also covers, for `matchTransferLegs`: the same ID twice, amounts that aren't exactly opposite in one currency, or legs that don't name each other's Account. No `transaction_id`.
- `getMatch`'s description: "A Match removed by reversing one of its legs, or by `unmatchTransferLegs`, gets 404."

**Version:** the merge commit of ticket 01 is tagged **`v0.16.0`**. It is additive. Both new operations answer 501 until tickets 02 and 03.

### Ledger: Match Transfer legs

A new application method, `Transactions.MatchTransferLegs(ctx, household, ids [2]uuid.UUID)`, runs in one database transaction in the Household scope. It returns the Match and whether it was new.

1. **Same ID twice:** `NOT_A_MATCHING_LEG`, before anything is read.
2. **Load both legs**, in Transaction ID order. Each ID in turn, the first sent before the second:
   - not found in the Household, not a Transfer leg (`!IsTransferLeg()`), or a reversal: **`NOT_A_TRANSFER_LEG`**, naming it.
3. **Already Matched to each other:** both legs carry the same non-nil `MatchID`, so return that Match with "not new". Nothing is recorded. This is checked before step 4.
4. Each ID in turn, the first sent before the second: Matched (to another leg) or reversed, so not `InTransit()`: **`LEG_NOT_IN_TRANSIT`**, naming it.
5. **Confirm**, through `ConfirmTransfer`. The Match Decider refuses legs that aren't each other's other side as `ErrLegsDontMatch`, which maps to **`NOT_A_MATCHING_LEG`**. Both legs record `TransactionMatched`. The caller is `confirmed_by`.

- **Months:** none are checked. Confirming a Match changes no amount, description or Posting (ADR-0024 amendment). `ConfirmTransfer` doesn't check months, and this command must not start.
- **Kinds:** not checked again. A leg can only be recorded between `CASH`, `BANK_ACCOUNT` and `CREDIT_CARD` Accounts (the Transaction Decider), and two legs that name each other are on those Accounts.
- **Concurrency:** two Matches racing for one leg: the leg's version check lets one through. The other gets a version conflict, which surfaces the way the rest of the API surfaces one. The legs' folds are written in Transaction ID order, so two crossing Matches can't deadlock.
- **Leg order in the Match:** `ConfirmTransfer`'s `first` and `second` are the legs in Account ID order (`inAccountOrder`'s rule), so the stored Match doesn't depend on the order the IDs were sent.

### Ledger: Unmatch Transfer legs

A new application method, `Transactions.UnmatchTransferLegs(ctx, household, match uuid.UUID)`, runs in one database transaction in the Household scope.

1. **Load the Match:** not found, or removed: `ErrMatchNotFound` (404).
2. **Inseparable:** load both legs and their Accounts. Refuse with **`ErrMatchInseparable`** (409 `/problems/match-inseparable`) when either leg is `CreatedByTransfer`, or both legs are on cash Accounts. The rule is the same as `cascades` in `corrections.go`, with either leg as `self`. Extract a helper that both use, so the two never drift apart.
3. **Remove:** the Match Decider's `RemoveMatch` gets a **reason**, which is `MatchRemovalUser` here, and both legs record `TransactionUnmatched`, as the existing `unmatch` does.

- **`MatchRemoved` gains `reason`** (`"reversed"` | `"user"`, JSON `reason`). The reverse path records `"reversed"`. Events already stored have none and decode as `"reversed"`. The fold doesn't keep it, so there's no fold schema bump. Nothing reads it yet, and the API doesn't show it.
- **Months:** none are checked. Removing a Match changes no amount, description or Posting (ADR-0024 amendment). A leg left In transit in a closed month never blocks a close, and the month stays closed.
- **Ingestion:** untouched. The legs' Imported transactions stay Accepted and linked.
- **Planning:** untouched. Occurrence Matches hang off `transaction.reversed`, and no context consumes `match.removed`.
- **Concurrency:** the Match's version check (two Unmatches, or an Unmatch racing a Reverse), and each leg's.

### HTTP

- Handlers map `TransferRefusedError` to 422 as today, adding `transaction_id` when the error carries a leg. The leg can travel the way `AccountError` carries `account_id`: a small `LegError{Transaction, Err}` is fine.
- `ErrMatchInseparable` maps to 409 `/problems/match-inseparable`.
- `matchTransferLegs` answers 201 with `Location` for a new Match, and 200 otherwise.

### Consistency

Add these rows to `docs/architecture/consistency.md`, after "Reverse Transaction (Transfer leg)":

| Command | Contexts | Immediate | Deferred |
|---|---|---|---|
| Match Transfer legs | Ledger | The same ID twice refused (`invalid-transfer`, `NOT_A_MATCHING_LEG`); both Transactions read, in Transaction ID order: one not the Household's, not a Transfer leg, or a reversal refused (`NOT_A_TRANSFER_LEG`, naming it in `transaction_id`); two legs already Matched to each other answer that Match and record nothing; a leg Matched elsewhere or reversed refused (`LEG_NOT_IN_TRANSIT`, naming it); then the Match confirmed by the Match Decider (legs that don't name each other's Account or whose amounts aren't exactly opposite in one currency: `NOT_A_MATCHING_LEG`), with the caller as `confirmed_by`, and both legs marked Matched, each by its own version check, so two Matches racing for one leg let only one through. No date window and no month check: a Match changes no amount (ADR-0024) | — |
| Unmatch Transfer legs | Ledger | The Match read (404 outside the Household or once removed); both legs and their Accounts read: a leg created by an Accept as Transfer, or two legs on cash Accounts, refused (409 `match-inseparable`), the rule Reverse uses to reverse both; otherwise the Match removed (`match.removed`, reason `user`) by its version check and both legs unmatched, each by its own, back to In transit. Nothing is booked or reversed, the Imported transactions stay Accepted, and no month is checked (ADR-0024) | — |

Also amend "Reverse Transaction (Transfer leg)": the Match removed (`match.removed`, reason `reversed`).

### Documentation

- **ADR-0026 amendment.** Replace the Consequence "There is still no standalone 'Match these two legs' command…" with:
  - *Amended (standalone Match):* two In transit legs that name each other with opposite amounts can be Matched directly, in any month, and a Match can be removed without reversing either leg. Removing it is refused when the legs are inseparable (an automatic cash leg, or cash ↔ cash), where reversing stays the fix.
  - Keep "An In transit leg left by mistake is fixed by reversing it…" but say it is now also fixed by Matching it.
- **ADR-0024:** no change. Its amendment already says a close doesn't lock Match state.
- **Glossaries:** no new term. "Match", "In transit" and "Transfer leg" already cover it, and "Unmatch" is already used for Occurrences.
- **`next-steps.md`:** remove item 2 once implemented.

### Delivery

- **Planned tickets:**
  - 01: contract, both operations answering 501, `v0.16.0`;
  - 02: Match Transfer legs;
  - 03: Unmatch Transfer legs, the `MatchRemoved` reason, the shared inseparable helper;
  - 04: docs (ADR-0026, consistency rows not written by 02–03, `next-steps.md`);
  - 05: UI hand-off note.
- **Order:** 01 → (02, 03 in parallel) → 05. 04 any time after 01.
- **UI hand-off** covers: offering Match on an In transit leg (picking the other from `in_transit=true` on its counterpart), offering Unmatch on a Matched leg (its `match_id`), handling `match-inseparable` by offering Reverse instead, and showing the three reasons.

## Testing Decisions

- **What a good test checks:** behaviour through the public interface. Decider tests go through `Decide`/`Evolve` (`decidertest`). Application behaviour is tested through HTTP integration tests (`apitest`, testcontainers PostgreSQL), and ogen validates every response against the contract. Tests never check internal structure.
- **Decider tests:**
  - `RemoveMatch` records its reason;
  - a `MatchRemoved` without `reason` decodes as `reversed` (a codec test with a stored payload).
- **HTTP tests, Match:**
  - **Bank ↔ card:** a −500 bank row and a +500 card row, each Accepted alone as a Transfer to the other's Account. Match them: 201 with `Location`, both legs share the `match_id`, `getMatch` returns both with the caller as `confirmed_by`, and `in_transit=true` lists neither.
  - **Manual cash ↔ bank:** Accept a −50 bank row as a Transfer to a cash Account, then reverse its automatic cash leg alone, so the bank leg stays In transit. Record a +50 manual cash leg naming the bank Account. Match the two: 201.
  - **Closed month:** the bank leg on 31 March, close March, the card leg on 2 April. Match: 201, and March stays closed.
  - **No date window:** legs 40 days apart Match.
  - **Retry:** the same pair again, in either order: 200, the same `match_id`, and no new event on the Match stream.
  - **Refusals** (nothing recorded):
    - three IDs, or one: 400;
    - the same ID twice: `NOT_A_MATCHING_LEG`;
    - an unknown ID, another Household's leg, a Transaction with a Category, the Opening balance Transaction, a reversal: `NOT_A_TRANSFER_LEG` naming it;
    - a leg Matched to another leg, a reversed leg: `LEG_NOT_IN_TRANSIT` naming it;
    - with both IDs bad, the first sent is named;
    - amounts not opposite, legs between different Account pairs, two legs on the same Account: `NOT_A_MATCHING_LEG`.
  - **Concurrency:** two Matches sharing one leg, run at once: exactly one succeeds.
- **HTTP tests, Unmatch:**
  - **Statement legs:** Unmatch a pair-Accepted bank ↔ card Transfer: 204. Both legs are In transit, both rows stay Accepted, both balances are unchanged, and `getMatch` gets 404. Then Match each leg to another correct leg: 201.
  - **Closed month:** Unmatch a Match whose leg is in a closed month: 204, and the month stays closed.
  - **Manual cash ↔ bank:** Unmatch is allowed, and both legs are In transit.
  - **Inseparable:** a bank row Accepted as a Transfer to cash (automatic cash leg): 409 `match-inseparable`. A cash ↔ cash entry: 409. Nothing changes.
  - **404:** an unknown Match, another Household's, one already Unmatched, one removed by reversing.
  - **Occurrence untouched:** an Occurrence of a Scheduled Transfer Matched to a leg stays Matched after the Transfer is Unmatched.
  - **Reverse after Unmatch:** reversing an Unmatched statement leg works as for any In transit leg.
- **Clock:** through the existing injected time source, never sleeping.
- **Prior art:** the Transfer tests of `statement-transfers/` (`statement_transfer_integration_test.go`, `accept_transfer_integration_test.go`), the reversing-legs tests, `closed_month_test.go`, and the Occurrence match/unmatch tests.

## Out of Scope

- **Per-leg Match suggestions** (`GET /transactions/{id}/match-suggestions`). Legs are found with `in_transit=true` per Account.
- **Matching legs that don't name each other's Account,** or whose amounts differ. A leg with the wrong counterpart is reversed and recorded again while its month is open.
- **Unmatching inseparable legs.** Reversing a leg stays the fix.
- **Showing why a Match was removed** in the API.
- **Transfers with loan or crypto wallet Accounts**: item 1 of `next-steps.md`.
- **The UI.** Ticket 05 writes the hand-off note.

## Further Notes

- **Decided in the grilling on 2026-12-05:**
  - `POST /matches` with `transaction_ids`, 201 with `Location` (Q1);
  - Unmatch in the same slice, refused for inseparable legs (Q2);
  - any two In transit legs, cash included (Q3);
  - no date window (Q4);
  - no new suggestions read (Q5);
  - backend spec, contract ticket tagged `v0.16.0`, UI hand-off (Q6, Q13);
  - three reasons plus `transaction_id` on `TransferProblem` (Q7);
  - an existing pair answers 200 and records nothing (Q8);
  - 409 `/problems/match-inseparable` (Q9);
  - `MatchRemoved.reason`, on the event only (Q10);
  - Unmatch: 204, 404 like `getMatch`, closed months allowed, Imported transactions stay Accepted (Q11);
  - ADR-0026 amendment and consistency rows, no new ADR or glossary term (Q12).
- **Decided while writing, for review:**
  - the "already Matched to each other" check runs before `LEG_NOT_IN_TRANSIT`, so the retry isn't refused;
  - legs are loaded and written in Transaction ID order, and stored in the Match in Account ID order;
  - the inseparable rule is one helper shared with Reverse's `cascades`.

## Comments

2026-12-05, from ticket 01:

- **`matchTransferLegs` has no 404.** A Household the caller isn't a member of can then only be answered through `default` (a 404 Problem still validates against it), while every other Household-scoped operation lists 404. Ticket 02 can live with that, but adding `'404': NotFound` is additive if we want it explicit. Left as specified.
