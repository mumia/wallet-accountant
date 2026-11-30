# 03: Rules, and Rule suggestions with conflicts

**What to build:** the `Rule` aggregate and its API (create, read, list, change, delete, enable and disable) without any retroactive apply yet, and Rule suggestions on pending rows, conflicts included. Spec: `../spec.md`, "Solution", "Matching", "Rules", "Contract" (Rules and `category_suggestions`) and "Testing Decisions".

**Blocked by:** 01

**Status:** resolved

- [x] Matching as a pure domain function (Rule, row → bool): `EQUALS`, `CONTAINS`, `STARTS_WITH` on normalised text; `account_id`; `direction`; every condition must hold; a row with no Party fails a `party` condition. Table-tested
- [x] Category fit: an Expense Rule is skipped on money in and an Income Rule on money out; zero takes either
- [x] The `Rule` aggregate (ADR-0011): created, changed, deleted events; Decider tests for every validation (`NO_TEXT_CONDITION`, `EMPTY_VALUE`, `DIRECTION_CATEGORY_KIND`, `UNKNOWN_ACCOUNT`), and the name rules (required, trimmed, 1–100 characters)
- [x] Migration: `rules` read model with RLS (ADR-0014), plus a unique index on the normalised name per Household (`rule-name-taken`)
- [x] Operations `listRules`, `createRule`, `getRule`, `changeRule`, `deleteRule`, with Idempotency-Key on writes. The `apply_retroactively` and `expected_count` fields are in the contract, but in this ticket a request that would apply is refused with 400 `not yet supported`. Ticket 04 removes that guard
- [x] Problem types `invalid-rule` and `rule-name-taken`. Internal and foreign Categories reuse `internal-category` and `invalid-category`
- [x] The suggestion function's Rule step: every enabled, fitting, matching Rule. Rules agreeing on a Category give one suggestion with every `rule_id`, ordered by Category name. When a Rule matches, learned and similar suggestions are hidden
- [x] Accept records `RULE` with the suggestion's Rule IDs when the chosen Category is a Rule suggestion
- [x] `category_source.rule_ids` may name deleted Rules. `getRule` on one gives 404
- [x] The spec's HTTP tests for Rules, Rule suggestions and conflicts, and the `RULE` source
- [x] `docs/architecture/consistency.md` rows for the Rule commands
- [x] `make generate` (ogen, Bruno: a request per operation), `make lint` and `make test-integration` pass
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-11-30, implementation notes:
  - Matching, Category fit and the Rule Decider are in `internal/ingestion/domain/rule.go`; the suggestion function is `domain.Suggest` in `suggest.go`, with the learned and similar lookups as a port (`SuggestionLookups`), tested with fakes. This also moves 01's and 02's step assembly out of the app layer, as their notes asked.
  - The Decider can't read the Ledger, so `CreateRule` and `ChangeRule` carry what it needs: the Category's kind and whether the Account condition names one of the Household's Accounts. `app.Rules` looks both up first. Internal and foreign Categories are refused before the Decider, with `internal-category` and `invalid-category`.
  - New Ledger port `LedgerCategories` (`Categories(ctx, tx)`, served by the new `ledgerapp.Categories.ListIn`). Suggestions read it once per page, only when the Household has an enabled Rule, for each Rule Category's kind (fit) and name (conflict order).
  - Migration `000031_rules`: the `rules` table is both the fold and the read model, like `connections`. A deleted Rule keeps its row, marked `deleted`, so `category_rule_ids` can still name it and a rebuild agrees. `name_key` is `domain.Normalise(name)`, written by the fold store; the partial unique index `rules_name_idx` on `(household_id, name_key) WHERE NOT deleted` gives `rule-name-taken` and serves the list order.
  - Events: `io.walletaccountant.ingestion.rule.{created,changed,deleted}.v1`. `changed` carries all of name, enabled, conditions and Category as they now are. A change that changes nothing records nothing.
  - The apply guard: `apply_retroactively: true` or any `expected_count` is refused before anything is read; a change to conditions or Category is refused after the Decider validated it, so a bad definition still says why, and the transaction is rolled back.
  - Accept already recorded `RULE` through `SourceOf` (ticket 01), so the only change there is that Rule suggestions now exist.
  - The Idempotency-Key middleware now also covers PATCH and DELETE, and stores an empty body as an empty `bytea`, not NULL (see the spec's Comments).
  - New `apitest.Response.AssertStatus`, for 204s.
  - HTTP tests: `rules_integration_test.go` and `rule_suggestions_integration_test.go`; RLS test for `rules` in the postgres adapter.

