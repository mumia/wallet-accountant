# 02: Similar suggestions with `pg_trgm`

**What to build:** when a pending row has no learned suggestion, suggest up to 3 Categories from Accepted rows whose Party, or description when the row has no Party, is *similar*. Spec: `../spec.md`, "Solution" step 3, "Learned and similar lookups" (similar and "Extension") and "Testing Decisions".

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] **First:** check whether the app's database role can `CREATE EXTENSION pg_trgm` on the CloudNativePG cluster (local and prod, ADR-0023). If it can, use a migration. If not, add it to the cluster's bootstrap SQL in `wallet-accountant-deploy` and note it here, so the user can apply it
- [ ] GIN trigram indexes on `party_key` and `description_key`
- [ ] The similar step: the same candidates as learned, `similarity()` at or above one threshold constant (`0.4`), best similarity per Category, top 3 Categories, `source: SIMILAR`. Runs only when the learned step found nothing
- [ ] Accepting a similar suggestion records `LEARNED`
- [ ] Batched per page, like 01
- [ ] HTTP tests: "MERCADONA SA" suggests from "MERCADONA"; a party-less row suggests from a similar description with different digits; at most 3; nothing under the threshold; a learned hit hides similar ones
- [ ] `make lint` and `make test-integration` pass
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments
