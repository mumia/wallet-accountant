# 01: Contract: Match and Unmatch Transfer legs in `api/openapi.yaml`

**What to build:** write the contract the spec settled, so the UI can pin its `openapi.yaml` to the merge commit. Both new operations answer 501 until their tickets. Spec: `../spec.md`, "Contract" and "Delivery".

**Blocked by:** —

**Status:** ready-for-agent

- [ ] `matchTransferLegs`: `POST /households/{household_id}/matches`, tag `Transactions`, body `TransferLegsMatching` (`transaction_ids`, required, uuid, `minItems: 2`, `maxItems: 2`); 201 `Match` with a `Location` header, 200 `Match` (already Matched to each other), 422 `TransferRefused`, 400, 401, `default`
- [ ] `unmatchTransferLegs`: `DELETE /households/{household_id}/matches/{match_id}`; 204, 404, 409 `/problems/match-inseparable`, 401, `default`
- [ ] New problem type `/problems/match-inseparable` (title "Match can't be removed"), described as: a leg created by an Accept as Transfer, or both legs on cash Accounts; reverse a leg instead
- [ ] `TransferProblem` gains optional `transaction_id` (uuid), for `NOT_A_TRANSFER_LEG` and `LEG_NOT_IN_TRANSIT`; its description updated
- [ ] `TransferProblem.reason` gains `NOT_A_TRANSFER_LEG` and `LEG_NOT_IN_TRANSIT`; `NOT_A_MATCHING_LEG`'s description also covers the same ID twice, amounts not exactly opposite in one currency, and legs that don't name each other's Account
- [ ] Descriptions:
  - `matchTransferLegs`: any two In transit legs naming each other's Account with exactly opposite amounts in one currency; no date window; any month, closed included; the caller is `confirmed_by`; legs found with `listTransactions?in_transit=true`; the refusal order;
  - `unmatchTransferLegs`: both legs back to In transit; nothing reversed or booked; Imported transactions stay Accepted; closed months allowed; Occurrence Matches untouched;
  - `getMatch`: a Match removed by reversing a leg, or by `unmatchTransferLegs`, gets 404
- [ ] Both handlers return `httpapi.ErrNotImplemented`, naming ticket 02 or 03
- [ ] `make generate`, with the generated ogen code and the Bruno collection committed (requests for both operations under `api/bruno/`)
- [ ] A test with one case per pending operation answering 501; each ticket deletes its own
- [ ] `make lint` and `make test-integration` pass
- [ ] After merge: annotated tag `v0.16.0` on the merge commit
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments
