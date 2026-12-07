# Next steps

## Features

### Done

- **Join a Household** (`join-household/`): merged in PR #42 and built in `wallet-accountant-ui`.
- **Cash Accounts and Transfers** (`cash-accounts-and-transfers/`): merged in PRs #43–#45, with the follow-ups `category-direction/` (#48) and `transfer-before-start-date/` (#50); built in `wallet-accountant-ui` (up to PR #61).
- **Transfers between statement Accounts** (`statement-transfers/`): bank ↔ bank and card repayments, Accepted alone, Matched to an In transit leg, or pair-Accepted with the other side's pending row (ADR-0026 amended). Its UI hand-off is ticket 06; the contract `v0.11.0` breaks the UI's suggestions read, so don't deploy it ahead of the UI change.
- **Party and bank names** (`party-names/`): merged in PRs #54–#55. CSV mappings read the bank's `payer` and `merchant` columns next to `payee`, kept on every Imported transaction as `bank_names`; the derived **Party** replaces Payee everywhere. The UI is fully updated to contract `v0.12.0`.
- **Rules and Category suggestions** (`rules-and-suggestions/`): merged in PRs #58–#64 and released as **`v0.13.0`** (2026-12-01). Learned and similar Category suggestions on pending rows, Rules (Party, description, Account, direction) with Conflicts shown, a Category source on every Accepted row (ADR-0027), and a retroactive apply with a paginated preview and undo. `pg_trgm` is created by migration, so the env repo needs nothing.
  - **The contract is additive**: `v0.13.0` can be deployed ahead of the UI.
  - **Reset local clusters with Accepted rows from before `v0.13.0`**: there's no backfill, so those rows teach no suggestions and an old Transfer leg isn't marked as one, which a Rule application could pick up (see the tag's upgrade notes).
  - **UI:** the hand-off note is `wallet-accountant-ui/.scratch/rules-and-suggestions/issues/01-backend-hand-off.md` (`needs-triage`); its spec isn't written yet.
  - #62 and #63 were merged into their chained bases after #61 had already reached `main`, so tickets 04 and 05 only reached `main` through #64. Next time, retarget a chained PR to `main` before merging it.
- **Budgets** (`budgets/`, ADR-0028): merged in PRs #67–#70 and released as **`v0.14.0`** (2026-12-02). Monthly or yearly Budgets on root Income and Expense Categories, Month overrides, month and year views, and the merge when a budgeted root is moved.
  - **The contract is additive**: `v0.14.0` can be deployed ahead of the UI.
  - **UI:** the hand-off note is `wallet-accountant-ui/.scratch/budgets/issues/01-backend-hand-off.md` (`needs-triage`), in mumia/wallet-accountant-ui#87; its spec isn't written yet.
  - The spec's Further Notes also hold every decision for spec B.
- **Scheduled transactions, Matching and Forecasts** (`scheduled-transactions/`, Planning spec B, ADR-0029): merged in PRs #71–#78 and released as **`v0.15.0`** (2026-12-04). Scheduled transactions for a Category or as a Scheduled Transfer, with a tolerance and a recurrence; Occurrences worked out when read, Matched (suggested, confirmed one by one or all at once, Unmatched) or Skipped; a Match badge on Transactions; a 12-month daily Forecast; and an hourly worker sweep that raises a missing-payment Notification.
  - **The contract is additive**: `v0.15.0` can be deployed ahead of the UI.
  - **The worker now runs an hourly sweep** (`planning.missing-payments`). On its first run it raises a Notification for every Occurrence that's already Overdue (see the tag's upgrade notes).
  - The docs (#77) and the UI hand-off (#78) were merged after the tag, so they aren't in `v0.15.0`; neither changes code.
  - **UI:** the hand-off note is `wallet-accountant-ui/.scratch/scheduled-transactions/issues/01-backend-hand-off.md` (`needs-triage`); its spec isn't written yet.
- **Matching and Unmatching Transfer legs directly** (`standalone-match/`, ADR-0026 amended): merged in PRs #80–#84. `POST /matches` Matches two In transit legs that name each other with opposite amounts, in any month and with no date window; `DELETE /matches/{id}` removes a Match without reversing, refused (409 `match-inseparable`) for an automatic cash leg or cash ↔ cash. `MatchRemoved` records a `reason` (`reversed` or `user`).
  - **The contract is additive**: released as **`v0.16.0`** (2026-12-06, the merge of #83), which can be deployed ahead of the UI.
  - **UI:** the hand-off note is `wallet-accountant-ui/.scratch/standalone-match/issues/01-backend-hand-off.md` (`needs-triage`); its spec isn't written yet.

### Small backend items

- **Ticket 18 of `statement-import-to-month-close/`** (read state per User over HTTP): no longer blocked now that members can join. `TestANewMemberSeesEarlierNotificationsUnread` covers its first checkbox; the second (once the second member marks it read, it's read for both) still needs a test.

### To specify, in suggested order

1. **Transfers with loan and crypto wallet Accounts.** From the statement-to-statement Transfers slice on, no Transfer may involve a `LOAN` or `CRYPTO_WALLET` Account, on either side, cash Transfers included (decided 2026-11-28). This feature brings them in:
   - **Loans:** the interest in a loan payment needs handling (its own row on the loan's statement, a split, or a loan kept by hand with a schedule).
   - **Crypto wallets:** how their statements arrive, and whether a wallet ↔ exchange ↔ bank move is one Transfer or two.
2. **Foreign-currency rows** (Bank rate and Reference rate, ADR-0002), and smaller items from earlier Out of Scope lists: split Transactions, a Household time zone, and reopening more than the latest closed month.

## Kubernetes deployment

Everything left after the implementation of `kubernetes-deployment/spec.md` (PRs mumia/wallet-accountant#8 and mumia/wallet-accountant-deploy#1). Each step is the user's. Ticket details are under `## Comments` in `kubernetes-deployment/issues/`.

### 1. Unblock CI

- [x] Add a read-only deploy key on `mumia/wallet-accountant-deploy`, with its private key as the secret `ENV_REPO_DEPLOY_KEY` in `mumia/wallet-accountant`. Done 2026-11-21: the key is generated in and kept by 1Password (`homelab-infra` / "wallet-accountant-deploy CI deploy key").
- [x] Set the variable `ENV_REPO_REF` to `kubernetes-deployment` (2026-11-21), so CI reads the env repo's PR branch. Delete it, or set it back to `main`, once mumia/wallet-accountant-deploy#1 merges.
- [x] Add CI to the env repo (2026-11-21): `.github/workflows/checks.yaml` runs `infra/check.sh`, `images-lock-check`, `prod-check` and `renovate-check` on every pull request. The variable `APP_REPO_REF` there is set to `kubernetes-deployment`; delete it, or set it back to `main`, once mumia/wallet-accountant#8 merges.
- [x] Require the app repo's checks on `main` (2026-11-21): the ruleset "Main" requires CI's eight jobs and Smoke's `local-smoke`, on top of a pull request, no force push and no deletion.
- [x] ~~Require the env repo's Checks jobs on `main`~~ Decided 2026-11-21: no enforcement. Rulesets on a private repo need GitHub Pro, and as the only developer the user relies on the Checks workflow's red/green status instead. This also means Flux's image automation needs no bypass to push to `main`.
- [x] Install the Renovate GitHub App on both repos (2026-11-21; also on `wallet-accountant-ui`, whose onboarding PR can wait until it has code).

### 2. Review and merge the PRs

- [x] Review and merge mumia/wallet-accountant-deploy#1 first (merged 2026-11-21 as `923dfe5`).
- [x] Review and merge mumia/wallet-accountant#8 (merged 2026-11-21 as `a50dd8c`).
- [x] Delete `ENV_REPO_REF` (wallet-accountant) and `APP_REPO_REF` (wallet-accountant-deploy), so CI reads `main` again (2026-11-21).

### 3. Local checks only you can run

- [x] Ticket 06's offline test: prefetch, turn the network off, then `make local-down`, `make local-up` and `make local-deploy`, bootstrap, and call `/api/me` from Bruno.
- [x] Add the mkcert CA in Bruno.

### 4. First release (ticket 09)

- [x] Tag `v0.1.0` and check that the release workflow publishes and signs the image and the chart.
- [x] Make both GHCR packages public.

### 5. Infrastructure (ticket 10)

- [x] Apply `infra/bootstrap` (Garage), then `infra/homelab` (k3s, Tailscale, OVH DNS, Flux bootstrap), following `infra/README.md`.
- [ ] Keep the printed copy of the age key.

### 6. Production (ticket 11)

Before the env repo's `main` reaches the cluster:

- [x] Create the 1Password items in the vault `homelab-infra`, including a second OVH API key limited to `migmar.eu`.
- [x] Put the age public key in `.sops.yaml`, run `clusters/prod/secrets/seal.sh`, then check with `REQUIRE_ENCRYPTED=1 clusters/prod/check.sh`.

First run:

- [x] Wait for the staging certificate, then switch to `letsencrypt-prod`.
- [x] Run the destroy-and-recreate check and record how long it takes: 15 minutes on 2026-12-06 (ticket 11).
- [x] Run `make prod-bootstrap`, then `make prod-bruno-env`, and redeem the code in Bruno.
- [x] Give your own Zitadel user the `admin` role.
- [x] Subscribe to the ntfy topic and read the first real alert.
- [x] Watch for: k3s not starting while Zitadel is down (workaround in the ticket), Flux's deploy key being blocked from pushing to `main` by branch protection, and the narrower OVH key's rights not being enough.

### 7. Backups (ticket 12)

- [x] Run the restore drill and sign it off (2026-12-07): drill 1 (PITR) 60 s, drill 2 (one database from its dump) 4 s, and a test alert reached ntfy. Log and procedures: the env repo's `runbooks/restore-postgresql.md`. Next drill due by 2027-03-31, every quarter after.
