# 02: Scheduled Transfers

**What to build:** Scheduled transactions that name a Counterpart Account instead of a Category. Spec: `../spec.md`, "Scheduled transaction aggregate" (Scheduled Transfer validation) and "Contract".

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] `counterpart_account_id` accepted on create and on a change. Exactly one of it and `category_id` (`CATEGORY_AND_TRANSFER`, `NO_CATEGORY_OR_TRANSFER`). A change can switch between a Category and a Counterpart Account
- [ ] Validation, with the reason names `invalid-transfer` uses:
  - `UNKNOWN_ACCOUNT` (not the Household's);
  - `SAME_ACCOUNT`;
  - `CURRENCY_MISMATCH`;
  - `ACCOUNT_KIND_NOT_SUPPORTED` (`LOAN` or `CRYPTO_WALLET`, on either side).
- [ ] The amount's sign is the Account's side, so a negative amount moves money to the Counterpart Account. There's no direction check, as for Transfer legs
- [ ] The Occurrences list and `getScheduledTransaction` show the Counterpart Account. `listScheduledTransactions?account_id=` also lists a Scheduled Transfer under its Counterpart Account
- [ ] Decider tests and HTTP tests for each reason, and a change from a Category to a Transfer
- [ ] `docs/architecture/consistency.md`: the Create and Change rows mention the Counterpart Account checks
- [ ] `make generate`, `make lint` and `make test-integration` pass
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
