# 05: Hand-off note for `wallet-accountant-ui`

**What to build:** once tickets 02 and 03 are merged, write a note for the UI repo explaining what changed in the API since `v0.15.0`, so the UI's spec can be written from it. It goes in the UI repo's `.scratch/standalone-match/issues/` as a `needs-triage` issue, following that repo's `docs/agents/issue-tracker.md`.

**Blocked by:** 02, 03

**Status:** ready-for-agent

- [ ] Nothing breaking: two new operations, two new reasons, an optional `transaction_id` on `TransferProblem`, a new problem type
- [ ] `matchTransferLegs`: when to offer it (an In transit leg), how to find the other leg (`listTransactions?in_transit=true` on the leg's counterpart, same currency, opposite amount), 201 vs 200
- [ ] `unmatchTransferLegs`: when to offer it (a Matched leg, via its `match_id`), and on 409 `match-inseparable` offer Reverse instead
- [ ] The three reasons and how to show them: `NOT_A_TRANSFER_LEG` and `LEG_NOT_IN_TRANSIT` name the leg in `transaction_id`; `NOT_A_MATCHING_LEG` is about the pair
- [ ] Examples: a Match, a retried Match (200), a refused Match, an Unmatch, an inseparable Unmatch
- [ ] The rules the UI must reflect: no date window; closed months allowed for both; Unmatch leaves the Imported transactions Accepted
- [ ] The tag to pin (`v0.16.0`, or the first release containing 02 and 03)

## Comments
