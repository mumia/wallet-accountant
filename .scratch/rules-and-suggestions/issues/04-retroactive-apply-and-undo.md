# 04: Retroactive apply, Rule applications and undo

**What to build:** the paginated preview, applying a Rule to Accepted Transactions (on create or enable when asked, and always on a change to conditions or Category), the **Rule application** record, and undo. Spec: `../spec.md`, "Retroactive apply", "Ledger", "Contract" and "Testing Decisions".

**Blocked by:** 03

**Status:** resolved

- [x] The set for a definition: Accepted, not a Transfer leg, source not `MANUAL`, matched and fitting, current Category different, closed months included. Computed in memory with the domain matcher from 03, with `overlapping_rule_ids` per item
- [x] `previewRule` (`POST …/rule-previews`): `count`, plus a cursor-paginated page ordered by Booking date descending, then ID. Records nothing
- [x] A Ledger port method that recategorises with `changeTransaction`'s Decider and checks, **without** marking the source Manual
- [x] Apply on `createRule` and `changeRule`: `expected_count` required whenever an apply happens, the set worked out again in the same database transaction, a mismatch refused with 409 `rule-preview-stale` (`expected_count`, `count`) and nothing recorded. Folds written in ID order. Each row gets `RULE` with `[rule_id]`. A rename alone doesn't apply, and `expected_count` with it is 400. A count of 0 records no Rule application. Remove 03's `not yet supported` guard
- [x] The `RuleApplication` aggregate and the `rule_applications` and `rule_application_items` read models (RLS), keeping every previous Category, source and Rule IDs
- [x] `listRuleApplications` (filter `rule_id`, newest first) and `listRuleApplicationItems` (paginated, with `outcome`)
- [x] `undoRuleApplication`, done once only (409 `rule-application-undone`). It restores items still Accepted with the applied Category and a `RULE` source naming this Rule, and skips the rest as `SKIPPED_CHANGED`, `SKIPPED_REVERSED` or `SKIPPED_CLOSED_MONTH`. Returns `restored` and `skipped`. Works after the Rule is deleted
- [x] Category totals and Budget actuals see the recategorisations, as for `changeTransaction`
- [x] Concurrency test: an Accept or `changeTransaction` racing an apply on the same row, where one is refused by the version check
- [x] The spec's HTTP tests for the retroactive apply and undo
- [x] `docs/architecture/consistency.md` rows for preview, the applying forms of create, change and enable, and undo
- [x] `make generate` (ogen, Bruno), `make lint` and `make test-integration` pass
- [ ] After merge: annotated tag `v0.13.0` on the merge commit
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-01, implementation notes:
  - Domain (`internal/ingestion/domain/ruleapplication.go`): `Recategorisations` (the set, latest first, with overlapping Rules), `UndoOutcome` (the four outcomes), and the `RuleApplication` Decider (`rule_application.{applied,undone}.v1`; when and by whom are the events' own time and actor). `ValidRuleDefinition` lets a preview be refused as a Rule would.
  - Transfer legs: an Imported transaction's fold couldn't tell an Uncategorised Accept from a Transfer leg (both have no `category_id`), so `ImportedTransactionAccepted` gains `transfer` and the read model `transfer_leg`. Not backfilled, as the spec's "no data to keep".
  - Migration `000032_rule_applications`: `transfer_leg`, and `rule_applications` (fold and read model) with `rule_application_items` (one row per item, by position), both with RLS.
  - Ledger: `SetCategory` split; `Transactions.Recategorise` runs the same checks in the caller's transaction without telling Ingestion, and `Transactions.Uncategorised` gives the Uncategorised Category for the preview's `current_category_id` and the items' `previous_category_id` (Ingestion keeps none for Uncategorised). New port methods `Ledger.Recategorise` and `LedgerCategories.Uncategorised`.
  - Apply (`app.applier`, shared by `Rules` and `RuleApplications`): set worked out again, count checked, then the set's folds locked `FOR UPDATE` in ID order and their versions compared with the read (a mismatch retries the command), Ledger recategorised in Transaction ID order, rows sourced `RULE` in ID order, Rule application recorded. Undo locks the same way and reads Open months with `AccountMonthsForShare`.
  - Event store: a PostgreSQL deadlock (`40P01`) is now retried as a version conflict. See the spec's Comments.
  - `TestApplyingARuleIsNotSupportedYet` replaced; `/problems/not-yet-supported` is gone.
  - HTTP tests: `rule_applications_integration_test.go` (preview, apply on create, change and enable, stale counts, 400s, undo with every outcome, after delete, rebuild, another Household, and a race with `changeTransaction`); RLS tests for both new tables.
