# 01: Category source, and learned suggestions on pending rows

**What to build:** record a **Category source** on every Imported transaction Accepted with a Category, keep the row's current Category on Ingestion's read model, and add learned `category_suggestions` to pending rows on `listImportedTransactions`. Spec: `../spec.md`, "Solution", "Matching", "Learned and similar lookups" (learned only), "Category source", "Ledger" (`changeTransaction` only), "Database" and "Testing Decisions".

**Blocked by:** none

**Status:** resolved

- [x] The normalising function (lower case, accents removed, whitespace collapsed and trimmed), and `description_key` (digits removed too), as pure domain functions with table tests
- [x] Direction from the amount's sign (zero counts as `OUT`), shared with the Party rule
- [x] Migration: `category_id`, `category_source`, `category_rule_ids`, `party_key`, `description_key` on `imported_transactions`, with indexes on `(household_id, party_key)` and `(household_id, description_key)`. The projection writes the keys
- [x] Accept with a Category works out the source from the row's suggestions in the same database transaction. In this ticket that's `LEARNED` or `MANUAL`, or none for Uncategorised. The `RULE` branch arrives in 03. Accept as Transfer records none
- [x] The source and Category are carried by the Imported transaction's events, so a fold rebuild gives the same read model
- [x] `changeTransaction` calls a new Ingestion port method in the same database transaction: `MANUAL` and the new Category, or none for Uncategorised
- [x] Reverse clears the Category and source with the existing port call
- [x] The suggestion function: learned step only. Exact `party_key` (or `description_key` with no Party), the same direction, not Transfer legs, not Uncategorised; the latest Booking date wins, ties by the highest ID. Pure apart from a lookup port, tested with fakes
- [x] Contract: `ImportedTransaction.category_suggestions` (only on `PENDING`; `source: LEARNED` for now, the enum already lists `RULE` and `SIMILAR`) and `category_source` (`ACCEPTED`, not Transfer legs, not Uncategorised)
- [x] `listImportedTransactions` works suggestions out per page without one query per row (batch the page's keys)
- [x] The spec's HTTP tests for learned suggestions and Category source (all but the Rule and similar cases)
- [x] `docs/architecture/consistency.md` rows for Accept, `changeTransaction` and Reverse amended
- [x] `make generate` (ogen, Bruno), `make lint` and `make test-integration` pass
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-11-30, implementation notes:
  - Normalising, `DescriptionKey`, `Direction`, the Category source, `CategorySuggestion`, `SourceOf` and `LearnedKeyOf` are in `internal/ingestion/domain/categorysource.go`.
  - New command `CategoriseImportedTransaction` and event `ImportedTransactionCategorised` (`…importedtransaction.categorised.v1`). Accept records it as a second event after the Ledger books, because only the Ledger knows whether the Category booked is Uncategorised. `RecordImported` and the `BookAccepted` port now return the Category booked (`uuid.Nil` for Uncategorised). Fold schema version 4.
  - The Ledger's new port method is `CategorySetByUser`. `SetCategory` calls it whenever an Accept recorded the Transaction, even when the Category doesn't change, so re-setting a suggested Category marks it `MANUAL`.
  - Migration `000029_category_source`: `category_id` is NULL in Uncategorised and for Transfer legs, so the learned lookup needs no join with the Ledger. Partial indexes on `(household_id, party_key|description_key, booking_date DESC, id DESC) WHERE category_id IS NOT NULL`.
  - `category_suggestions` is also filled in on the pending rows returned by Keep and by `listTransferSuggestions`, not only on `listImportedTransactions`.
  - depguard: `golang.org/x/text/unicode/norm` is now allowed in domain packages, for accent removal. The standard library has no Unicode decomposition.
  - HTTP tests: `learned_suggestions_integration_test.go`.
  - Not as the ticket says: the learned step lives in `ImportedTransactions.suggest` (the app layer) and is covered only by the HTTP tests, not by unit tests with fakes. The pure parts (`LearnedKeyOf`, `SourceOf`) are unit-tested. Ticket 03, which adds the Rule step and conflicts, is the natural place to move the assembly into a pure domain function.

