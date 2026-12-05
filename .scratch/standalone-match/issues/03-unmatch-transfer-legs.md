# 03: Unmatch Transfer legs without reversing

**What to build:** `unmatchTransferLegs` removes a Match and puts both legs back In transit, without reversing or booking anything, closed months included. It's refused for inseparable legs (an automatic cash leg, or cash ↔ cash). `MatchRemoved` records why it was removed. Spec: `../spec.md`, "Ledger: Unmatch Transfer legs" and "HTTP", stories 7 and 8.

**Blocked by:** 01

**Status:** resolved

- [x] `RemoveMatch` and `MatchRemoved` gain a reason (`"reversed"` | `"user"`, JSON `reason`); the reverse path records `"reversed"`; a stored `MatchRemoved` without it decodes as `"reversed"`; the fold doesn't keep it (no fold schema bump)
- [x] One inseparable helper, used by Reverse's `cascades` and by Unmatch: either leg `CreatedByTransfer`, or both legs on cash Accounts. Reverse's behaviour is unchanged (its tests still pass)
- [x] `Transactions.UnmatchTransferLegs(ctx, household, match)` in one database transaction in the Household scope:
  - Match not found or removed: `ErrMatchNotFound`;
  - inseparable: `ErrMatchInseparable`;
  - otherwise `RemoveMatch` (`"user"`) and both legs `TransactionUnmatched`, reusing `unmatch`
- [x] No month check (pin with tests; don't add one); Ingestion and Planning untouched
- [x] Handler: 204; `ErrMatchNotFound` → 404; `ErrMatchInseparable` → 409 `/problems/match-inseparable`; remove the 501 and its test case
- [x] Consistency rows: Unmatch Transfer legs (the spec's text); Reverse Transaction (Transfer leg) says `match.removed`, reason `reversed`
- [x] Decider tests: `RemoveMatch` records its reason; codec test: a stored `MatchRemoved` payload without `reason` decodes as `"reversed"`
- [x] HTTP tests:
  - a pair-Accepted bank ↔ card Transfer Unmatched: 204; both legs In transit, both rows still Accepted, balances unchanged, `getMatch` 404; then each leg Matched to another correct leg (once 02 is in; otherwise Accept a new row with `match_transaction_id`);
  - a Match with a leg in a closed month: 204, the month stays closed;
  - manual cash ↔ bank: 204, both legs In transit;
  - inseparable: a bank row Accepted as a Transfer to cash (automatic cash leg): 409; a cash ↔ cash entry: 409; nothing changes;
  - 404: unknown, another Household's, already Unmatched, removed by reversing;
  - an Occurrence of a Scheduled Transfer Matched to a leg stays Matched after the Transfer is Unmatched;
  - reversing an Unmatched statement leg works as for any In transit leg

## Comments

2026-12-05, implementation notes:

- **Base:** PR #81 (the contract) was merged into `standalone-match-spec`, not `main`, so `main` has no contract yet. This branch starts from the contract commit (`7f88182`) merged with `main`, as ticket 02's does. `v0.16.0` isn't tagged yet.
- **Unknown reason:** the Match Decider refuses a `RemoveMatch` without `"reversed"` or `"user"` (`ErrUnknownMatchRemoval`), so a caller can't forget to say why.
- **Old events:** `MatchRemoved.UnmarshalJSON` starts from `"reversed"` and reads the stored JSON over it. Tested through the real codec (`internal/ledger/app/match_test.go`).
- **Inseparable helper:** `inseparable(a, b)` is `cascades` with either leg as `self`; `cascades` keeps its own rule and its cash check is now `bothCash`. Reverse's tests pass unchanged.
- **Race with Reverse:** a Reverse that removes the Match between Unmatch's read and its `RemoveMatch` makes the Decider refuse with `ErrMatchRemoved`; that is answered as `ErrMatchNotFound` (404), as if the Match had been read already removed.
- **Re-Matching after Unmatch:** ticket 02 isn't merged, so the statement test re-Matches each leg by Accepting a new row with `match_transaction_id` (a two-rows-each bank and card fixture, Unmatched after a wrong pair Accept).
- **`apitest.EventData`:** new, to check the `reason` each `match.removed` recorded (`user` for Unmatch, `reversed` for Reverse), since the API doesn't show it.
- **Tests:** `internal/ingestion/adapters/http/unmatch_transfer_integration_test.go`, beside the statement fixtures. Helper names don't clash with ticket 02's.
- **501 test:** the `unmatchTransferLegs` case is removed from `TestStandaloneMatchOperationsAnswerNotImplementedYet`; the test now only covers `matchTransferLegs`, which ticket 02 removes. Merging the two branches means deleting the test.
- **Consistency:** the Unmatch row goes right after "Reverse Transaction (Transfer leg)", where ticket 02 also puts its Match row, so the merge has a one-line conflict there: Match first, then Unmatch, per the spec.

