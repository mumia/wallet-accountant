# 01: Category source, and learned suggestions on pending rows

**What to build:** record a **Category source** on every Imported transaction Accepted with a Category, keep the row's current Category on Ingestion's read model, and add learned `category_suggestions` to pending rows on `listImportedTransactions`. Spec: `../spec.md`, "Solution", "Matching", "Learned and similar lookups" (learned only), "Category source", "Ledger" (`changeTransaction` only), "Database" and "Testing Decisions".

**Blocked by:** none

**Status:** ready-for-agent

- [ ] The normalising function (lower case, accents removed, whitespace collapsed and trimmed), and `description_key` (digits removed too), as pure domain functions with table tests
- [ ] Direction from the amount's sign (zero counts as `OUT`), shared with the Party rule
- [ ] Migration: `category_id`, `category_source`, `category_rule_ids`, `party_key`, `description_key` on `imported_transactions`, with indexes on `(household_id, party_key)` and `(household_id, description_key)`. The projection writes the keys
- [ ] Accept with a Category works out the source from the row's suggestions in the same database transaction. In this ticket that's `LEARNED` or `MANUAL`, or none for Uncategorised. The `RULE` branch arrives in 03. Accept as Transfer records none
- [ ] The source and Category are carried by the Imported transaction's events, so a fold rebuild gives the same read model
- [ ] `changeTransaction` calls a new Ingestion port method in the same database transaction: `MANUAL` and the new Category, or none for Uncategorised
- [ ] Reverse clears the Category and source with the existing port call
- [ ] The suggestion function: learned step only. Exact `party_key` (or `description_key` with no Party), the same direction, not Transfer legs, not Uncategorised; the latest Booking date wins, ties by the highest ID. Pure apart from a lookup port, tested with fakes
- [ ] Contract: `ImportedTransaction.category_suggestions` (only on `PENDING`; `source: LEARNED` for now, the enum already lists `RULE` and `SIMILAR`) and `category_source` (`ACCEPTED`, not Transfer legs, not Uncategorised)
- [ ] `listImportedTransactions` works suggestions out per page without one query per row (batch the page's keys)
- [ ] The spec's HTTP tests for learned suggestions and Category source (all but the Rule and similar cases)
- [ ] `docs/architecture/consistency.md` rows for Accept, `changeTransaction` and Reverse amended
- [ ] `make generate` (ogen, Bruno), `make lint` and `make test-integration` pass
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments
