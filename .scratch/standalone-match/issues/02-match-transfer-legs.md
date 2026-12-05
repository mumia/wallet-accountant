# 02: Match two In transit Transfer legs

**What to build:** `matchTransferLegs` links two In transit legs that name each other's Account with exactly opposite amounts, in any month, with no date window. The same pair sent again answers the existing Match. Spec: `../spec.md`, "Ledger: Match Transfer legs" and "HTTP", stories 1–6.

**Blocked by:** 01

**Status:** resolved

- [x] `Transactions.MatchTransferLegs(ctx, household, ids)` in one database transaction in the Household scope, returning the Match and whether it is new
- [x] Refusal order:
  1. the same ID twice: `NOT_A_MATCHING_LEG`, before anything is read;
  2. each ID, the first sent before the second: not the Household's, not a Transfer leg, or a reversal: `NOT_A_TRANSFER_LEG`, naming it;
  3. both legs carry the same non-nil `MatchID`: answer that Match, record nothing;
  4. each ID, the first sent before the second: Matched elsewhere or reversed: `LEG_NOT_IN_TRANSIT`, naming it;
  5. `ConfirmTransfer`: `ErrLegsDontMatch` → `NOT_A_MATCHING_LEG`
- [x] Legs loaded in Transaction ID order; passed to `ConfirmTransfer` in Account ID order, so the stored Match doesn't depend on the request's order
- [x] No month check and no kind check (pin with tests; don't add one)
- [x] `transaction_id` carried on the refusal (a small `LegError{Transaction, Err}`, like `AccountError` for `account_id`) and filled in by the problem mapper
- [x] Handler: 201 with `Location` for a new Match, 200 for an existing one; remove the 501 and its test case
- [x] Consistency row: Match Transfer legs (the spec's text)
- [x] HTTP tests:
  - bank ↔ card, each row Accepted alone as a Transfer to the other's Account, then Matched: 201 with `Location`, shared `match_id`, `getMatch` returns both with the caller as `confirmed_by`, `in_transit=true` lists neither;
  - manual cash ↔ bank: a −50 bank row Accepted as a Transfer to cash, its automatic cash leg reversed alone, a +50 manual cash leg naming the bank Account; Match: 201;
  - closed month: the 31 March leg, March closed, the 2 April leg; Match: 201, March stays closed;
  - legs 40 days apart Match;
  - retry, in either order: 200, the same `match_id`, no new event on the Match stream;
  - refusals, nothing recorded: one or three IDs (400); the same ID twice (`NOT_A_MATCHING_LEG`); an unknown ID, another Household's leg, a Transaction with a Category, the Opening balance Transaction, a reversal (`NOT_A_TRANSFER_LEG` naming it); a leg Matched to another, a reversed leg (`LEG_NOT_IN_TRANSIT` naming it); both IDs bad names the first sent; amounts not opposite, legs between different Account pairs, two legs on the same Account (`NOT_A_MATCHING_LEG`);
  - two Matches sharing one leg, run at once: exactly one succeeds

## Comments

2026-12-05, implementation notes:

- **Fold write order:** the legs are read in Transaction ID order and handed to `ConfirmTransfer` in Account ID order, which writes them in that order. The spec's "Concurrency" note says written in Transaction ID order; Account ID order is just as fixed for a given pair (two legs that name each other are on different Accounts), so crossing Matches of one pair still can't deadlock, and `ConfirmTransfer` stays unchanged for the Accept paths.
- **A leg Matched or reversed after it was read:** under READ COMMITTED, a racing Match can commit between the read and `ConfirmTransfer`, whose `MatchTransaction` then refuses the leg. That is turned into a version conflict, so the transaction runs again and answers `LEG_NOT_IN_TRANSIT` naming the leg, rather than `NOT_A_MATCHING_LEG`.
- **No 404 in the contract** (spec comment from ticket 01): a Household the caller isn't a member of leaves through `default` as a 404, through a new `httpapi.ErrNotFound` that `NewError` maps to `NotFoundProblem`. Tested.
- **Tests:** `internal/ingestion/adapters/http/standalone_match_integration_test.go`, beside the statement fixtures. The manual cash leg case uses the fixture's ATM row (−100), not −50. The closed-month case uses January/February (the fixture's months) rather than March/April.
- **501 test:** the `matchTransferLegs` case is removed from `TestStandaloneMatchOperationsAnswerNotImplementedYet`; ticket 03 removes the last one.
