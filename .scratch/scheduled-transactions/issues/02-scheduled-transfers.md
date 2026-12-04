# 02: Scheduled Transfers

**What to build:** Scheduled transactions that name a Counterpart Account instead of a Category. Spec: `../spec.md`, "Scheduled transaction aggregate" (Scheduled Transfer validation) and "Contract".

**Blocked by:** 01

**Status:** resolved

- [x] `counterpart_account_id` accepted on create and on a change. Exactly one of it and `category_id` (`CATEGORY_AND_TRANSFER`, `NO_CATEGORY_OR_TRANSFER`). A change can switch between a Category and a Counterpart Account
- [x] Validation, with the reason names `invalid-transfer` uses:
  - `UNKNOWN_ACCOUNT` (not the Household's);
  - `SAME_ACCOUNT`;
  - `CURRENCY_MISMATCH`;
  - `ACCOUNT_KIND_NOT_SUPPORTED` (`LOAN` or `CRYPTO_WALLET`, on either side).
- [x] The amount's sign is the Account's side, so a negative amount moves money to the Counterpart Account. There's no direction check, as for Transfer legs
- [x] The Occurrences list and `getScheduledTransaction` show the Counterpart Account. `listScheduledTransactions?account_id=` also lists a Scheduled Transfer under its Counterpart Account
- [x] Decider tests and HTTP tests for each reason, and a change from a Category to a Transfer
- [x] `docs/architecture/consistency.md`: the Create and Change rows mention the Counterpart Account checks
- [x] `make generate`, `make lint` and `make test-integration` pass
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-04, implementation notes:
  - Domain: `TermRequest` takes the Counterpart Account's facts (`Counterpart *AccountFacts`), and `AccountFacts` gained `CanTransfer` (false for loans and crypto wallets). `checkTerm` checks `SAME_ACCOUNT`, `CURRENCY_MISMATCH` and `ACCOUNT_KIND_NOT_SUPPORTED` and skips the direction check for a Transfer.
  - App: `term` reads the Counterpart Account through `LedgerAccounts.Account`. One that isn't the Household's is `UNKNOWN_ACCOUNT`. With both a Category and a Counterpart Account, neither is read and the Decider refuses `CATEGORY_AND_TRANSFER`.
  - Nothing changed in storage or the HTTP problem mapping: ticket 01 had already put in `counterpart_account_id` (the column, the request and term fields, the `account_id` filter) and every reason.
  - Contract: `Occurrence` gained an optional `counterpart_account_id`, the Counterpart Account of the term that produced it (decided with the user on 2026-12-04; see the comment on the spec).
