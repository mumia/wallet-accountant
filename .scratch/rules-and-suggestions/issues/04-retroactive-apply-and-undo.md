# 04: Retroactive apply, Rule applications and undo

**What to build:** the paginated preview, applying a Rule to Accepted Transactions (on create or enable when asked, and always on a change to conditions or Category), the **Rule application** record, and undo. Spec: `../spec.md`, "Retroactive apply", "Ledger", "Contract" and "Testing Decisions".

**Blocked by:** 03

**Status:** ready-for-agent

- [ ] The set for a definition: Accepted, not a Transfer leg, source not `MANUAL`, matched and fitting, current Category different, closed months included. Computed in memory with the domain matcher from 03, with `overlapping_rule_ids` per item
- [ ] `previewRule` (`POST …/rule-previews`): `count`, plus a cursor-paginated page ordered by Booking date descending, then ID. Records nothing
- [ ] A Ledger port method that recategorises with `changeTransaction`'s Decider and checks, **without** marking the source Manual
- [ ] Apply on `createRule` and `changeRule`: `expected_count` required whenever an apply happens, the set worked out again in the same database transaction, a mismatch refused with 409 `rule-preview-stale` (`expected_count`, `count`) and nothing recorded. Folds written in ID order. Each row gets `RULE` with `[rule_id]`. A rename alone doesn't apply, and `expected_count` with it is 400. A count of 0 records no Rule application. Remove 03's `not yet supported` guard
- [ ] The `RuleApplication` aggregate and the `rule_applications` and `rule_application_items` read models (RLS), keeping every previous Category, source and Rule IDs
- [ ] `listRuleApplications` (filter `rule_id`, newest first) and `listRuleApplicationItems` (paginated, with `outcome`)
- [ ] `undoRuleApplication`, done once only (409 `rule-application-undone`). It restores items still Accepted with the applied Category and a `RULE` source naming this Rule, and skips the rest as `SKIPPED_CHANGED`, `SKIPPED_REVERSED` or `SKIPPED_CLOSED_MONTH`. Returns `restored` and `skipped`. Works after the Rule is deleted
- [ ] Category totals and Budget actuals see the recategorisations, as for `changeTransaction`
- [ ] Concurrency test: an Accept or `changeTransaction` racing an apply on the same row, where one is refused by the version check
- [ ] The spec's HTTP tests for the retroactive apply and undo
- [ ] `docs/architecture/consistency.md` rows for preview, the applying forms of create, change and enable, and undo
- [ ] `make generate` (ogen, Bruno), `make lint` and `make test-integration` pass
- [ ] After merge: annotated tag `v0.13.0` on the merge commit
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments
