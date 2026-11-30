# 03: Rules, and Rule suggestions with conflicts

**What to build:** the `Rule` aggregate and its API (create, read, list, change, delete, enable and disable) without any retroactive apply yet, and Rule suggestions on pending rows, conflicts included. Spec: `../spec.md`, "Solution", "Matching", "Rules", "Contract" (Rules and `category_suggestions`) and "Testing Decisions".

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] Matching as a pure domain function (Rule, row → bool): `EQUALS`, `CONTAINS`, `STARTS_WITH` on normalised text; `account_id`; `direction`; every condition must hold; a row with no Party fails a `party` condition. Table-tested
- [ ] Category fit: an Expense Rule is skipped on money in and an Income Rule on money out; zero takes either
- [ ] The `Rule` aggregate (ADR-0011): created, changed, deleted events; Decider tests for every validation (`NO_TEXT_CONDITION`, `EMPTY_VALUE`, `DIRECTION_CATEGORY_KIND`, `UNKNOWN_ACCOUNT`), and the name rules (required, trimmed, 1–100 characters)
- [ ] Migration: `rules` read model with RLS (ADR-0014), plus a unique index on the normalised name per Household (`rule-name-taken`)
- [ ] Operations `listRules`, `createRule`, `getRule`, `changeRule`, `deleteRule`, with Idempotency-Key on writes. The `apply_retroactively` and `expected_count` fields are in the contract, but in this ticket a request that would apply is refused with 400 `not yet supported`. Ticket 04 removes that guard
- [ ] Problem types `invalid-rule` and `rule-name-taken`. Internal and foreign Categories reuse `internal-category` and `invalid-category`
- [ ] The suggestion function's Rule step: every enabled, fitting, matching Rule. Rules agreeing on a Category give one suggestion with every `rule_id`, ordered by Category name. When a Rule matches, learned and similar suggestions are hidden
- [ ] Accept records `RULE` with the suggestion's Rule IDs when the chosen Category is a Rule suggestion
- [ ] `category_source.rule_ids` may name deleted Rules. `getRule` on one gives 404
- [ ] The spec's HTTP tests for Rules, Rule suggestions and conflicts, and the `RULE` source
- [ ] `docs/architecture/consistency.md` rows for the Rule commands
- [ ] `make generate` (ogen, Bruno: a request per operation), `make lint` and `make test-integration` pass
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments
