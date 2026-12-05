# 03: Unmatch Transfer legs without reversing

**What to build:** `unmatchTransferLegs` removes a Match and puts both legs back In transit, without reversing or booking anything, closed months included. It's refused for inseparable legs (an automatic cash leg, or cash ↔ cash). `MatchRemoved` records why it was removed. Spec: `../spec.md`, "Ledger: Unmatch Transfer legs" and "HTTP", stories 7 and 8.

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] `RemoveMatch` and `MatchRemoved` gain a reason (`"reversed"` | `"user"`, JSON `reason`); the reverse path records `"reversed"`; a stored `MatchRemoved` without it decodes as `"reversed"`; the fold doesn't keep it (no fold schema bump)
- [ ] One inseparable helper, used by Reverse's `cascades` and by Unmatch: either leg `CreatedByTransfer`, or both legs on cash Accounts. Reverse's behaviour is unchanged (its tests still pass)
- [ ] `Transactions.UnmatchTransferLegs(ctx, household, match)` in one database transaction in the Household scope:
  - Match not found or removed: `ErrMatchNotFound`;
  - inseparable: `ErrMatchInseparable`;
  - otherwise `RemoveMatch` (`"user"`) and both legs `TransactionUnmatched`, reusing `unmatch`
- [ ] No month check (pin with tests; don't add one); Ingestion and Planning untouched
- [ ] Handler: 204; `ErrMatchNotFound` → 404; `ErrMatchInseparable` → 409 `/problems/match-inseparable`; remove the 501 and its test case
- [ ] Consistency rows: Unmatch Transfer legs (the spec's text); Reverse Transaction (Transfer leg) says `match.removed`, reason `reversed`
- [ ] Decider tests: `RemoveMatch` records its reason; codec test: a stored `MatchRemoved` payload without `reason` decodes as `"reversed"`
- [ ] HTTP tests:
  - a pair-Accepted bank ↔ card Transfer Unmatched: 204; both legs In transit, both rows still Accepted, balances unchanged, `getMatch` 404; then each leg Matched to another correct leg (once 02 is in; otherwise Accept a new row with `match_transaction_id`);
  - a Match with a leg in a closed month: 204, the month stays closed;
  - manual cash ↔ bank: 204, both legs In transit;
  - inseparable: a bank row Accepted as a Transfer to cash (automatic cash leg): 409; a cash ↔ cash entry: 409; nothing changes;
  - 404: unknown, another Household's, already Unmatched, removed by reversing;
  - an Occurrence of a Scheduled Transfer Matched to a leg stays Matched after the Transfer is Unmatched;
  - reversing an Unmatched statement leg works as for any In transit leg

## Comments
