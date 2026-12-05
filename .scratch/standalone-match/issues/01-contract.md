# 01: Contract: Match and Unmatch Transfer legs in `api/openapi.yaml`

**What to build:** write the contract the spec settled, so the UI can pin its `openapi.yaml` to the merge commit. Both new operations answer 501 until their tickets. Spec: `../spec.md`, "Contract" and "Delivery".

**Blocked by:** —

**Status:** resolved

- [x] `matchTransferLegs`: `POST /households/{household_id}/matches`, tag `Transactions`, body `TransferLegsMatching` (`transaction_ids`, required, uuid, `minItems: 2`, `maxItems: 2`); 201 `Match` with a `Location` header, 200 `Match` (already Matched to each other), 422 `TransferRefused`, 400, 401, `default`
- [x] `unmatchTransferLegs`: `DELETE /households/{household_id}/matches/{match_id}`; 204, 404, 409 `/problems/match-inseparable`, 401, `default`
- [x] New problem type `/problems/match-inseparable` (title "Match can't be removed"), described as: a leg created by an Accept as Transfer, or both legs on cash Accounts; reverse a leg instead
- [x] `TransferProblem` gains optional `transaction_id` (uuid), for `NOT_A_TRANSFER_LEG` and `LEG_NOT_IN_TRANSIT`; its description updated
- [x] `TransferProblem.reason` gains `NOT_A_TRANSFER_LEG` and `LEG_NOT_IN_TRANSIT`; `NOT_A_MATCHING_LEG`'s description also covers the same ID twice, amounts not exactly opposite in one currency, and legs that don't name each other's Account
- [x] Descriptions:
  - `matchTransferLegs`: any two In transit legs naming each other's Account with exactly opposite amounts in one currency; no date window; any month, closed included; the caller is `confirmed_by`; legs found with `listTransactions?in_transit=true`; the refusal order;
  - `unmatchTransferLegs`: both legs back to In transit; nothing reversed or booked; Imported transactions stay Accepted; closed months allowed; Occurrence Matches untouched;
  - `getMatch`: a Match removed by reversing a leg, or by `unmatchTransferLegs`, gets 404
- [x] Both handlers return `httpapi.ErrNotImplemented`, naming ticket 02 or 03
- [x] `make generate`, with the generated ogen code and the Bruno collection committed (requests for both operations under `api/bruno/`)
- [x] A test with one case per pending operation answering 501; each ticket deletes its own
- [x] `make lint` and `make test-integration` pass
- [ ] After merge: annotated tag `v0.16.0` on the merge commit
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

2026-12-05, implementation notes:

- **`Idempotency-Key`:** both operations take the optional header, as every other mutating operation does. It isn't in the spec's list, but it changes no shape.
- **`Location` is `required: true`** on the 201, so the generated response type can't leave it out.
- **`MatchInseparable`:** a named response (Problem schema) carrying the `/problems/match-inseparable` description.
- **`TransferLegsMatching.transaction_ids`** has a two-ID `example`, so the generated Bruno request sends a valid body instead of one ID (400).
- **501 test:** `TestStandaloneMatchOperationsAnswerNotImplementedYet` in `internal/ledger/adapters/http/standalone_match_integration_test.go`, run against a real cash ↔ cash Transfer; tickets 02 and 03 delete their own case.
