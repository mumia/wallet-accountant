-- Ingestion: an Accepted Imported transaction keeps the Category its Ledger
-- Transaction has and where it came from (ADR-0027), and every row keeps
-- its normalised Party and description, which learned Category suggestions
-- look rows up by (.scratch/rules-and-suggestions, ticket 01). category_id
-- is NULL in Uncategorised, as a Transfer leg, and while the row isn't
-- Accepted. There is no data to keep, so nothing is backfilled.
ALTER TABLE imported_transactions
    ADD COLUMN category_id       uuid,
    ADD COLUMN category_source   text CHECK (category_source IN ('RULE', 'LEARNED', 'MANUAL')),
    ADD COLUMN category_rule_ids uuid[] NOT NULL DEFAULT '{}',
    ADD COLUMN party_key         text NOT NULL DEFAULT '',
    ADD COLUMN description_key   text NOT NULL DEFAULT '',
    ADD CONSTRAINT imported_transactions_category_has_source
        CHECK ((category_id IS NULL) = (category_source IS NULL));

-- Learned suggestions: the latest Accepted row with a Category, by Party or
-- by description.
CREATE INDEX imported_transactions_learned_party_idx ON imported_transactions (household_id, party_key, booking_date DESC, id DESC)
    WHERE category_id IS NOT NULL;

CREATE INDEX imported_transactions_learned_description_idx ON imported_transactions (household_id, description_key, booking_date DESC, id DESC)
    WHERE category_id IS NOT NULL;
