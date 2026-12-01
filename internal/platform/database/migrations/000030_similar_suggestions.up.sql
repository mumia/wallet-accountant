-- Ingestion: similar Category suggestions compare a pending row's
-- normalised Party, or description, with Accepted rows' by trigram
-- similarity (.scratch/rules-and-suggestions, ticket 02). pg_trgm is a
-- trusted extension, so wa_owner, which owns the database, may create it
-- (checked on the CloudNativePG cluster, ADR-0023).
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- The rows similar suggestions learn from, by Party or by description.
CREATE INDEX imported_transactions_similar_party_idx ON imported_transactions USING gin (party_key gin_trgm_ops)
    WHERE category_id IS NOT NULL;

CREATE INDEX imported_transactions_similar_description_idx ON imported_transactions USING gin (description_key gin_trgm_ops)
    WHERE category_id IS NOT NULL;
