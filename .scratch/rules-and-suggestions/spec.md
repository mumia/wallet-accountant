# Spec: Rules and Category suggestions

Status: ready-for-agent

Today every pending Imported transaction reaches the review screen with no Category, and a Household member picks one for every row, every month. This spec makes the system **suggest** Categories: learned from how the Household categorised the same Party before, and from **Rules** the Household writes ("Party contains MERCADONA → Groceries"). It also lets a Rule be applied to Transactions already Accepted, and that apply can be undone. It was decided with the user on 2026-11-29 and 2026-11-30 (see "Further Notes").

This spec covers only the backend. The last ticket writes a hand-off note for `../wallet-accountant-ui`. The contract change is **additive**: nothing the UI reads or sends today changes.

## Problem Statement

Statement imports are monthly, and most rows are the same shops, salaries and bills as last month. A member categorises each one by hand, so the review is slow and the same Party can end up in different Categories from month to month. When a member decides that a Party belongs somewhere else ("Amazon is Household, not Shopping"), they fix past Transactions one at a time.

## Solution

**Suggestions on pending rows.** Each pending Imported transaction carries a list of **Category suggestions**, worked out when it's read. Nothing is stored. The User still Accepts every row and confirms its Category. Nothing is Accepted automatically. The suggestions are worked out in three steps, and each step runs only if the one before it found nothing:
1. **Rules.** Every enabled Rule matching the row gives its Category, except a Rule whose Category doesn't fit the row's direction (ADR-0004). Rules that agree on a Category give one suggestion naming all of them. Two or more different Categories is a **conflict**: the UI shows them all and the User picks.
2. **Learned.** The Category of the Household's most recent Accepted Transaction with the same Party and direction, read from its *current* Category. A row with no Party compares descriptions exactly instead.
3. **Similar.** Up to 3 Categories from Accepted Transactions whose Party is similar (trigram similarity), or whose description, digits stripped, is similar when the row has no Party.

**Category source.** Every Transaction Accepted from an Imported transaction, other than a Transfer leg, records where its Category came from (ADR-0027):
- **Rule**: the Rules that suggested it;
- **Learned**: a learned or similar suggestion;
- **Manual**: any other Category, or any later recategorisation;
- no source: in Uncategorised.

**Rules.** A Household's named instructions, each enabled or disabled, with conditions on the Party, the description, the Account and the direction, all of which must hold. Text conditions compare with *equals*, *contains* or *starts with*, ignoring case and accents. Any member manages them.

**Applying a Rule retroactively.** A Rule can also recategorise Accepted Transactions it matches, except Manual ones. This happens:
- always, on a change to its conditions or Category;
- when the member chooses it, on creating a Rule or enabling a disabled one.

First, a paginated preview shows every Transaction it would change. Then the apply records a **Rule application** that keeps every previous Category, and the Rule application can be undone.

## User Stories

1. As a member, I want a pending row to come with a suggested Category, so that most of my monthly review is confirming, not choosing.
2. As a member, I want rows from a Party I've categorised before to suggest the same Category, without writing anything, so that suggestions start working on my second import.
3. As a member, I want a corrected Category to become the new suggestion, so that the system learns from my fixes.
4. As a member, I want a near-identical Party ("MERCADONA SA" vs "MERCADONA") to still suggest something, so that small spelling changes don't leave me without help.
5. As a member, I want rows without a Party (fees, interest) to get suggestions from their description, so that fixed bank lines are handled too.
6. As a member, I want to write a Rule like "Party contains MERCADONA → Groceries", so that I decide the Category for a Party once.
7. As a member, I want to limit a Rule to one Account or one direction, so that a refund from a shop doesn't land in its Expense Category.
8. As a member, I want to see every Category two clashing Rules suggest, and pick, so that a conflict never silently hides one of my Rules.
9. As a member, I want to see why a Category was suggested (which Rule, or learned), so that I can trust it or fix the Rule.
10. As a member, I want to pause a Rule without deleting it, so that I can try things.
11. As a member, I want a new Rule to optionally fix past Transactions too, so that a decision I make today applies to my history.
12. As a member, I want a changed Rule to update the Transactions it categorised, so that my Rules and my books agree.
13. As a member, I want a Rule never to overwrite a Category I chose by hand, so that my deliberate choices stay.
14. As a member, I want to see exactly which Transactions a Rule will change before it does, page by page, so that a large change is never a surprise.
15. As a member, I want to undo a Rule's retroactive change, so that a mistake costs nothing.
16. As a member, I want undo to leave alone Transactions I've changed since, and to tell me which, so that undo never overwrites newer work.

## Implementation Decisions

### Matching (one domain module)

- **Normalising text** for Rules and for learned suggestions:
  - lower case;
  - accents removed (Unicode NFD, combining marks dropped);
  - every run of whitespace collapsed to one space;
  - leading and trailing whitespace trimmed.

  It's a pure function with its own table tests, and the only place this normalisation exists.
- **Direction:** money in for a positive amount, money out for a negative or zero amount, as the Party rule does (`domain.BankNames.Party`).
- **A Rule matches a row** when every condition it has holds:
  - `party` / `description` compared normalised with `EQUALS`, `CONTAINS` or `STARTS_WITH`;
  - `account_id` equals the row's Account;
  - `direction` equals the row's direction.

  A row with no Party never matches a `party` condition. Matching is a pure domain function (Rule, row → bool), table-tested.
- **Category fit:** a Rule whose Category is Expense never suggests for money in, and an Income one never for money out (zero takes either, ADR-0004). Such a Rule is skipped for that row, during suggestions and during a retroactive apply.
- **The suggestion function** takes a row, the Household's enabled Rules, and the learned and similar lookups. It returns the ordered suggestion list described under "Solution". It's pure apart from the lookups, which are passed in as ports, and is tested with fakes.

### Learned and similar lookups

- Ingestion's `imported_transactions` read model gains:
  - **`category_id`** (uuid, nullable): the row's current Category, kept up to date on Accept, on `changeTransaction`, on a retroactive apply, on undo, and cleared on Reversal. Learned lookups never read the Ledger.
  - **`category_source`** (`RULE`, `LEARNED`, `MANUAL`, or null).
  - **`category_rule_ids`** (uuid[]).
  - **`party_key`** and **`description_key`**: the normalised Party, and the normalised description with every digit removed and whitespace collapsed again. Both are written by the projection.
- **Learned:**
  - Candidates: Accepted rows of the Household that are not Transfer legs, have a non-null `category_id` other than Uncategorised, the same `party_key` (or the same `description_key` when the row has no Party) and the same direction.
  - The one with the latest Booking date wins, ties broken by the highest ID.
  - It's one indexed query: index on `(household_id, party_key)`, and `(household_id, description_key)`.
- **Similar:**
  - The same candidates, compared with `pg_trgm` `similarity()` on `party_key` (or on `description_key` for a row with no Party), at or above a threshold constant (start at `0.4`, kept in one place).
  - The best similarity per Category wins, and the top 3 Categories are kept.
  - The exact matches from the learned step aren't possible here, because that step found nothing.
  - GIN trigram indexes on both keys.
- **Extension:** `pg_trgm` is created by migration. Ticket 02 first checks that the app's database role may create it on the CloudNativePG cluster (ADR-0023). If it can't, the extension goes into the cluster's bootstrap SQL in the env repo instead, and the ticket says so.

### Category source (ADR-0027)

- **Accept** with a Category works out the source inside the same database transaction, from the row's suggestions at that moment:
  - the chosen Category is a Rule suggestion: `RULE` with that suggestion's Rule IDs;
  - it's a learned or similar suggestion: `LEARNED`;
  - Uncategorised or none: no source;
  - otherwise: `MANUAL`.
- **Accept as Transfer** records no source.
- **`changeTransaction`** on a Transaction linked to an Imported transaction calls the Ingestion port in the same database transaction. It sets `MANUAL` and the new `category_id`, or no source when the new Category is Uncategorised.
- **Reverse** clears `category_id` and the source when the row returns to pending (the existing port call).
- The Imported transaction's events carry the source (`CategorySourceSet`, or fields on the existing Accepted event), so the fold and the read model agree after a rebuild.

### Rules

- **Aggregate:** `Rule`, event-sourced in Ingestion (ADR-0011), with the events created, changed (name, conditions, Category, enabled) and deleted. A stored fold and a `rules` read model hold the current Rules of each Household.
- **Validation (422 `/problems/invalid-rule`, with a `reason`):**
  - at least one of `party` or `description` (`NO_TEXT_CONDITION`);
  - each text value non-empty after normalising (`EMPTY_VALUE`);
  - a `direction` that contradicts the Category's kind: `IN` with Expense, `OUT` with Income (`DIRECTION_CATEGORY_KIND`).

  An Internal Category gets 422 `/problems/internal-category`, and a Category that isn't the Household's 422 `/problems/invalid-category`, both as Accept does. An Account that isn't the Household's gets 422 `/problems/invalid-rule` with `UNKNOWN_ACCOUNT`.
- **Name:** required, trimmed, 1–100 characters, unique in the Household after normalising (409 `/problems/rule-name-taken`).
- **Delete and disable** never touch Accepted Transactions. A deleted Rule's ID stays in `category_rule_ids`, and reads show it as deleted.

### Retroactive apply

- **Who it touches**, for a Rule definition D (proposed conditions and Category): every Accepted Imported transaction of the Household that meets all of these:
  - it isn't a Transfer leg;
  - its source isn't `MANUAL`;
  - D matches it and D's Category fits its direction;
  - its current Category differs from D's;
  - closed months included (ADR-0024 allows a Category change; a Rule's Category is never Uncategorised).

  It overwrites Transactions sourced from other Rules too. Each item says which other enabled Rules also match it (`overlapping_rule_ids`).
- **Computed in memory:** the candidates (Accepted, non-Manual, not Transfer legs) are loaded from the read model and filtered with the same domain matcher as suggestions, so a preview and a suggestion never disagree. That's fine at Household scale (thousands of rows at most).
- **Preview:**
  - `POST /households/{household_id}/rule-previews` takes a definition and an optional `rule_id` (the Rule being changed or enabled, left out of `overlapping_rule_ids`).
  - It returns `count` plus a cursor-paginated page of items, ordered by Booking date descending, then ID.
  - It records nothing. A `POST` is used because the definition is a body.
- **Apply**, on create (with `apply_retroactively: true`), on enable (the same flag), and on any change to `conditions` or `category_id` (always):
  - The request carries `expected_count`, which is required whenever an apply happens.
  - The server works the set out again in the same database transaction. If the count differs, it's 409 `/problems/rule-preview-stale` and nothing is recorded.
  - If it matches, every Transaction is recategorised through the Ledger, each Imported transaction gets source `RULE` with `[rule_id]`, and one **Rule application** is recorded.
  - A rename alone doesn't apply, and `expected_count` is then refused (400).
  - A count of 0 records no Rule application.
- **Rule application:**
  - An event-sourced aggregate in Ingestion. It holds the Rule, when and by whom, and for each Transaction: the Imported transaction, the previous Category and source (and Rule IDs), and the applied Category.
  - Read model: `rule_applications`, plus `rule_application_items`.
- **Undo:** `POST /households/{household_id}/rule-applications/{rule_application_id}/undo`.
  - Undone at most once (409 `/problems/rule-application-undone`).
  - Allowed at any time, even after the Rule is changed or deleted.
  - Each item whose Imported transaction is still Accepted with the applied Category and source `RULE` naming this Rule gets its previous Category and source back, through the Ledger.
  - Every other item is skipped and keeps its state: `SKIPPED_CHANGED` (its Category or source changed since) or `SKIPPED_REVERSED` (no longer Accepted).
  - A previous Category of Uncategorised in a closed month can't be restored (ADR-0024), so that item is skipped as `SKIPPED_CLOSED_MONTH`.
  - The response gives the `restored` and `skipped` counts. Each item's outcome is shown in the items read.
  - The Rule's definition isn't touched.
- **Immediate:** the apply and its undo each run in one database transaction (ADR-0013). Imported transaction folds are written in ID order, and Ledger Transactions recategorised in ID order, so two applies can't deadlock. A concurrent Accept, change or reversal of a touched row fails its version check, and the whole command is refused and can be retried.

### Contract

Every addition below goes into `api/openapi.yaml` in the ticket that builds it. None of them may change shape without a comment on this spec.

- **`ImportedTransaction`** gains:
  - `category_suggestions` (array, only on `PENDING` rows; empty array when none): each `{ category_id, source: RULE | LEARNED | SIMILAR, rule_ids }`, where `rule_ids` is only present for `RULE`. Ordered as worked out, and Rule suggestions by Category name.
  - `category_source` (object, only on `ACCEPTED` rows that aren't Transfer legs, and only when not in Uncategorised): `{ kind: RULE | LEARNED | MANUAL, rule_ids }`.
- **`RuleConditions`:**
  - `party` and `description`: each `{ operator: EQUALS | CONTAINS | STARTS_WITH, value }`;
  - `account_id`;
  - `direction: IN | OUT`.
- **`Rule`:** `{ rule_id, name, enabled, conditions, category_id, created_at, updated_at }`.
- **Operations:**
  - `listRules`: `GET /households/{household_id}/rules`, cursor-paginated, ordered by name.
  - `createRule`: `POST …/rules` with `{ name, enabled, conditions, category_id, apply_retroactively?, expected_count? }`. Returns 201 with `{ rule, rule_application_id? }`.
  - `getRule`: `GET …/rules/{rule_id}`. A deleted Rule is 404.
  - `changeRule`: `PATCH …/rules/{rule_id}` with `{ name?, enabled?, conditions?, category_id?, apply_retroactively?, expected_count? }`. `apply_retroactively` only with `enabled: true` on a disabled Rule. Returns 200 with `{ rule, rule_application_id? }`.
  - `deleteRule`: `DELETE …/rules/{rule_id}` returns 204.
  - `previewRule`: `POST …/rule-previews` with `{ rule_id?, conditions, category_id }`, and `cursor` and `limit` as query parameters. Returns `{ count, items, next_cursor? }`. Each item is `{ imported_transaction_id, transaction_id, account_id, booking_date, amount, party?, description, current_category_id, current_source?, new_category_id, overlapping_rule_ids }`.
  - `listRuleApplications`: `GET …/rule-applications?rule_id=`, cursor-paginated, newest first. Each is `{ rule_application_id, rule_id, applied_at, applied_by, count, undone_at?, undone_by? }`.
  - `listRuleApplicationItems`: `GET …/rule-applications/{id}/items`, cursor-paginated. Each item is `{ imported_transaction_id, transaction_id, previous_category_id, previous_source?, applied_category_id, outcome: APPLIED | RESTORED | SKIPPED_CHANGED | SKIPPED_REVERSED | SKIPPED_CLOSED_MONTH }`.
  - `undoRuleApplication`: `POST …/rule-applications/{id}/undo` with an Idempotency-Key. Returns `{ rule_application, restored, skipped }`.
- **Writes** (create, change, delete, undo) take an Idempotency-Key, as other commands do.
- **New problem types:** `invalid-rule` (with `reason`), `rule-name-taken`, `rule-preview-stale` (with `expected_count` and `count`), `rule-application-undone`.
- **Version:** additive only. The merge commit of ticket 04 is tagged **`v0.13.0`**. Earlier tickets aren't tagged.

### Ledger

- **`changeTransaction`** calls the new Ingestion port method (`CategoryChangedByUser`) for a Transaction that has an Imported transaction.
- **Retroactive apply and undo** recategorise through a Ledger port method that runs the same Decider as `changeTransaction`, but **without** marking the source Manual. Ingestion sets `RULE` (or the previous source) itself. It reuses `changeTransaction`'s checks: refused for a reversed Transaction or a reversal, and never to Uncategorised in a closed month.
- **Effects:** Category totals and Budget actuals react to these recategorisations as they already do to `changeTransaction`.

### Database

New migrations after `000028_bank_names`:
- the `pg_trgm` extension (see the "Extension" bullet above);
- on `imported_transactions`: `category_id`, `category_source`, `category_rule_ids`, `party_key`, `description_key`, with their indexes;
- `rules`, `rule_applications` and `rule_application_items` read models, each with RLS like every other table (ADR-0014).

No backfill: there's no data to keep (decided by the user).

### Documentation

Ticket 05:
- **`internal/ingestion/CONTEXT.md`:**
  - **Rule** reshaped: named, enabled or disabled, conditions all of which hold, and suggesting a Category with no ordering;
  - new entries: **Category suggestion** (`_Avoid_: prediction, auto-category`), **Category source** (`_Avoid_: origin, provenance`), **Rule application** (`_Avoid_: run, batch, bulk edit`), and **Conflict** if it's needed as a term;
  - **Accepted** updated so it says the source is recorded.
- **`docs/architecture/consistency.md`:** rows for create, change, enable, disable and delete Rule, preview, undo, and the amended Accept, `changeTransaction` and Reverse rows.
- **`CONTEXT-MAP.md`:** Ledger → Ingestion now also covers `changeTransaction` marking the source Manual. Ingestion → Ledger covers retroactive recategorisation.
- **ADR-0027** (written during the grilling): read it again against the final code, and amend it only if the code shows it's wrong.

### Delivery

- **Tickets:**
  - 01: Category source, and learned suggestions on pending rows;
  - 02: similar suggestions (`pg_trgm`);
  - 03: Rules (create, read, change, delete, enable) and Rule suggestions with conflicts;
  - 04: retroactive apply: preview, apply on create, change and enable, Rule applications, undo; tag `v0.13.0`;
  - 05: glossary, consistency and context-map updates;
  - 06: UI hand-off note.
- **Order:** 01 → 02 and 01 → 03 → 04. 05 after 04. 06 after 02 and 04.
- **Additive for the UI:** deploying `v0.13.0` before the UI change breaks nothing.

## Testing Decisions

- **What a good test checks:** behaviour through the public interface:
  - domain table tests for normalising, matching, Category fit and the suggestion order;
  - Decider tests through `Decide`/`Evolve` (`decidertest`) for Rule and Rule application;
  - HTTP integration tests (`apitest`, testcontainers PostgreSQL), with ogen validating every response against the contract.
- **Normalising:** "  Café   LUA " → "cafe lua"; "MERCADONA" equals "mercadona". `description_key` strips digits ("COMPRA 4532 MERCADONA 12/11" → "compra mercadona /").
- **Matching:** each operator; conditions combined with AND; a row with no Party fails a `party` condition; a direction condition on a zero amount (counts as `OUT`).
- **Suggestions (HTTP):**
  - a second import of a Party Accepted into Groceries suggests Groceries (`LEARNED`);
  - after `changeTransaction` to Household, it suggests Household;
  - a Transfer leg or an Uncategorised Accept teaches nothing;
  - a row with no Party learns from an identical description;
  - "MERCADONA SA" suggests from "MERCADONA" (`SIMILAR`), capped at 3;
  - a matching Rule hides learned and similar suggestions;
  - two Rules with different Categories give two suggestions; two with the same Category give one naming both;
  - an Expense Rule on a refund is skipped, and learned suggestions apply;
  - a disabled Rule suggests nothing;
  - only pending rows carry suggestions.
- **Category source (HTTP):**
  - Accept with the Rule's Category: `RULE`;
  - Accept with the learned one: `LEARNED`;
  - Accept with another Category: `MANUAL`;
  - Accept with no Category: none;
  - `changeTransaction`: `MANUAL`;
  - Reverse: cleared.
- **Rules (HTTP):** every `invalid-rule` reason, `rule-name-taken` (case- and accent-insensitive), internal and foreign Categories, an Account that isn't the Household's, another Household's Rule (404), and a deleted Rule (404).
- **Retroactive apply (HTTP):**
  - the preview lists exactly the non-Manual, non-Transfer matches whose Category differs, across closed months, paginated, with `overlapping_rule_ids`;
  - create with `apply_retroactively` and the right count applies, and with a wrong count gives 409 with nothing changed;
  - a change to conditions always applies, a rename doesn't, and `expected_count` on a rename is 400;
  - enabling with the flag applies;
  - Manual Transactions are never touched;
  - Category totals reflect the apply.
- **Undo (HTTP):**
  - it restores every untouched item;
  - it skips an item recategorised since (`SKIPPED_CHANGED`), one reversed since (`SKIPPED_REVERSED`), and one whose previous Category was Uncategorised in a month since closed (`SKIPPED_CLOSED_MONTH`);
  - a second undo gives 409;
  - undo works after the Rule is deleted.
- **Concurrency:** an Accept racing an apply on the same row: one of them is refused by the version check, and the books stay consistent.
- **Prior art:** `party_integration_test.go`, the Accept and `changeTransaction` tests, and `listTransferSuggestions`' tests for a suggestions read.

## Out of Scope

- **Auto-Accept** at import, and a bulk "Accept every suggested row" command.
- **Rules suggesting a Transfer** to an Account (`listTransferSuggestions` covers Transfers).
- **Rules and suggestions for hand-entered Transactions** (cash), and suggestions while typing.
- **Amount ranges, date conditions, regex, OR between conditions, Rule ordering and priorities.**
- **Rule statistics** (how many Transactions a Rule categorised).
- **Bulk recategorising without a Rule.**
- **Party aliases** ("AMZN MKTP ES*2K4" → "Amazon").
- **The UI.** Ticket 06 writes the hand-off note.

## Further Notes

- **Decided in the grilling on 2026-11-29 and 2026-11-30:**
  - both learned suggestions and Rules, in separate tickets, learned first (R1 Q1);
  - suggest only, the User always Accepts (R1 Q2);
  - worked out when read (R1 Q3);
  - Rules suggest only Categories (R1 Q4);
  - a change always applies to Accepted Transactions, a create offers the choice, and the apply is undoable (R1 Q5);
  - every member manages Rules (R1 Q6);
  - match on Party, description, Account and direction, all required (R2 Q1);
  - equals, contains, starts with, ignoring case and accents (R2 Q2);
  - no Rule order: several Categories is a conflict the User resolves (R2 Q3);
  - a Rule whose Category doesn't fit the direction is skipped (R2 Q4);
  - learned keyed on Party, because descriptions are noisy (R2 Q5);
  - a retroactive apply skips Manual Categories, which needs a Category source (R2 Q6);
  - closed months included (R2 Q7);
  - a paginated preview (R2 Q8);
  - Rule applications, undoable at any time, with changed rows skipped (R2 Q9);
  - delete has no effect on Accepted Transactions (R2 Q10);
  - Imported rows only (R2 Q11);
  - fuzzy fallback on the Party, then on the description (R3 Q1, R4 Q1);
  - learned and similar suggestions shown only when no Rule matches (R3 Q2);
  - the sources Rule, Learned, Manual, with no existing data (R3 Q3);
  - an apply overwrites other Rules' Categories, flagged as overlapping (R3 Q4);
  - the apply works the set out again and is refused on a count mismatch (R3 Q5);
  - immediate (R3 Q6);
  - a required name, an Enabled flag (R3 Q7);
  - enable and disable mirror create and delete, and a rename doesn't apply (R4 Q2);
  - validation (R4 Q3);
  - every agreeing Rule recorded in the source (R4 Q4);
  - the source kept in Ingestion, recorded in ADR-0027 (R4 Q5);
  - never touch Transfers (R4 Q6);
  - suggestions embedded in `listImportedTransactions` (R4 Q7).
- **Filled in by Claude, accepted by the user:** similar suggestions count as Learned in the source, and a Rule application can be undone only once.
- **Decided while writing this spec**, not discussed separately; challenge them in a comment:
  - Ingestion keeps the current `category_id` on its read model, so learned lookups don't cross into the Ledger;
  - the similarity threshold starts at 0.4;
  - `SKIPPED_CLOSED_MONTH` exists because an undo to Uncategorised in a closed month is impossible;
  - the problem type names;
  - the URL shapes.

## Comments

- 2026-11-30, ticket 03 (additions, not shape changes; challenge them here):
  - **More `invalid-rule` reasons.** `INVALID_NAME` for a name that is blank once trimmed (the contract's `minLength` can't see spaces), and `UNKNOWN_OPERATOR` and `UNKNOWN_DIRECTION` for values the API doesn't know (both fields are `x-extensible-enum`, so ogen passes them through). The spec's four reasons are unchanged.
  - **`/problems/not-yet-supported`** is the 400's problem type for a request that would apply a Rule. Ticket 04 removes it. In ticket 03 that includes any change to `conditions` or `category_id`, since such a change always applies: only renames, enable and disable go through.
  - **Idempotency-Key on PATCH and DELETE.** The middleware only honoured it on POST, so `changeRule` and `deleteRule` wouldn't have been safe to retry. It now covers POST, PATCH and DELETE for every operation. Fixing it showed a latent bug: an empty 204 body was stored as NULL, so a 204 under a key never completed and its retry got 409 `idempotency-key-in-use`.
  - The 201 and 200 bodies of `createRule` and `changeRule` are the schema `RuleWritten` (`{ rule, rule_application_id? }`), and a page of Rules is `RulePage`.
- 2026-12-01, ticket 04 (additions, not shape changes; challenge them here):
  - **"So two applies can't deadlock" doesn't hold on its own.** Every recategorisation also appends to the Transaction's Account stream, so two applies, or an apply and a `changeTransaction` on another row of the same Account, take stream locks in orders no ID ordering fixes. The event store now retries a PostgreSQL deadlock (`40P01`) like a version conflict. Folds are still written in ID order as specified.
  - **A version check needs a lock here.** The apply reads its set unlocked, so it then locks the set's folds `FOR UPDATE` in ID order and checks they are at the versions read; one that moved on retries the command, which then usually refuses with `rule-preview-stale`. Without this, a `changeTransaction` committing between the read and the write would be overwritten with `RULE`.
  - **Transfer legs are recorded** on `ImportedTransactionAccepted` (`transfer`) and the read model (`transfer_leg`): `category_id` is NULL for both a Transfer leg and Uncategorised, and the apply must skip only the first.
  - **400s for `apply_retroactively` and `expected_count`** use the plain `about:blank` problem with a detail, as request validation does: apply without a count, a count without an apply (a rename included), and `apply_retroactively` that doesn't enable a disabled Rule.
  - **`createRule` and `changeRule` 409** is now the `RuleConflictProblem` schema (`rule-name-taken`, or `rule-preview-stale` with `expected_count` and `count`).
  - **Uncategorised as an ID.** `current_category_id` and `previous_category_id` give the Household's Uncategorised Category for a row with none.
  - **Undo of a row whose previous Category no longer exists** skips it as `SKIPPED_CHANGED`.
  - **`previewRule` declares an Idempotency-Key**, as every POST must here, though it records nothing.
  - **`apply_retroactively` on create** is allowed whether or not the new Rule is enabled.

- 2026-12-01, ticket 05 (wording differences found while checking the docs; the code is right, challenge them here):
  - **Learned for a row with no Party** compares the description with its digits removed (`description_key`), as similar does, not the exact description as "Solution" step 2 says.
  - **The Ingestion port method** `changeTransaction` calls is named `CategorySetByUser`, not `CategoryChangedByUser`.
