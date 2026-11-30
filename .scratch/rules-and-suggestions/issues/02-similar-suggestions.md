# 02: Similar suggestions with `pg_trgm`

**What to build:** when a pending row has no learned suggestion, suggest up to 3 Categories from Accepted rows whose Party, or description when the row has no Party, is *similar*. Spec: `../spec.md`, "Solution" step 3, "Learned and similar lookups" (similar and "Extension") and "Testing Decisions".

**Blocked by:** 01

**Status:** resolved

- [x] **First:** check whether the app's database role can `CREATE EXTENSION pg_trgm` on the CloudNativePG cluster (local and prod, ADR-0023). If it can, use a migration. If not, add it to the cluster's bootstrap SQL in `wallet-accountant-deploy` and note it here, so the user can apply it
- [x] GIN trigram indexes on `party_key` and `description_key`
- [x] The similar step: the same candidates as learned, `similarity()` at or above one threshold constant (`0.4`), best similarity per Category, top 3 Categories, `source: SIMILAR`. Runs only when the learned step found nothing
- [x] Accepting a similar suggestion records `LEARNED`
- [x] Batched per page, like 01
- [x] HTTP tests: "MERCADONA SA" suggests from "MERCADONA"; a party-less row suggests from a similar description with different digits; at most 3; nothing under the threshold; a learned hit hides similar ones
- [x] `make lint` and `make test-integration` pass
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-11-30, implementation notes:
  - **Extension:** checked on the local CloudNativePG cluster (`apps-db`, `ghcr.io/cloudnative-pg/postgresql:19.0-system-trixie`, the same image as prod): `wa_owner` can `CREATE EXTENSION pg_trgm`, because it's a trusted extension and `wa_owner` owns the database. So it's in migration `000030_similar_suggestions`, and nothing changes in `wallet-accountant-deploy`. The testcontainers setup creates `wa_owner` the same way (non-superuser, database owner), so CI runs the same path.
  - Migration `000030_similar_suggestions`: the extension, and partial GIN trigram indexes on `party_key` and `description_key` `WHERE category_id IS NOT NULL`, like 01's learned indexes.
  - `domain.SimilarityThreshold` (`0.4`) and `domain.MaxSimilarSuggestions` (`3`) in `internal/ingestion/domain/categorysource.go`.
  - New reader method `SimilarCategories`: one query per page, like `LearnedCategories`. It sets `pg_trgm.similarity_threshold` for the transaction and filters with `%`, so the trigram indexes can serve it. Ties in similarity are broken by Category ID.
  - `ImportedTransactions.suggest` asks for similar Categories only for keys with no learned hit. `SourceOf` already turned a `SIMILAR` suggestion into `LEARNED`.
  - HTTP tests: `similar_suggestions_integration_test.go`. Fixture similarities were measured with `pg_trgm` first ("MERCADO CENTRAL" vs "MERCADONA" is 0.37, the near-miss under the threshold). `newLearningFixture` now wraps a `newNamedStatementFixture` that takes the statement.
  - As in 01, the step assembly stays in the app layer and is covered by the HTTP tests. Ticket 03 is still the place to move it into a pure domain function.
