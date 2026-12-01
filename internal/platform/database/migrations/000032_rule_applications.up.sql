-- Ingestion: retroactive apply of Rules (.scratch/rules-and-suggestions,
-- ticket 04).
--
-- An Accepted Imported transaction records whether it is a Transfer leg, so
-- a Rule never applies to one: category_id is NULL both for a Transfer leg
-- and in Uncategorised. There is no data to keep, so nothing is
-- backfilled.
ALTER TABLE imported_transactions ADD COLUMN transfer_leg boolean NOT NULL DEFAULT false;

-- The Rule application fold (ADR-0011), which is also the
-- rule_applications read model: a Rule recategorising Accepted
-- Transactions, and its undo. Household-scoped: household_id, forced
-- row-level security and the standard policy (ADR-0014).
CREATE TABLE rule_applications (
    household_id   uuid        NOT NULL,
    id             uuid        PRIMARY KEY,
    rule_id        uuid        NOT NULL,
    applied_at     timestamptz NOT NULL,
    applied_by     uuid        NOT NULL,
    item_count     int         NOT NULL,
    undone         boolean     NOT NULL,
    undone_at      timestamptz,
    undone_by      uuid,
    version        bigint      NOT NULL,
    schema_version int         NOT NULL,
    CONSTRAINT rule_applications_undone CHECK (undone = (undone_at IS NOT NULL) AND undone = (undone_by IS NOT NULL))
);

-- listRuleApplications: newest first, for the Household or one Rule.
CREATE INDEX rule_applications_household_idx ON rule_applications (household_id, applied_at DESC, id DESC);
CREATE INDEX rule_applications_rule_idx ON rule_applications (household_id, rule_id, applied_at DESC, id DESC);

-- Every row a Rule application recategorised, in the order it recorded
-- them (position), with its Category and source before, the Category
-- applied, and what its undo did with it (outcome; APPLIED until then).
CREATE TABLE rule_application_items (
    household_id            uuid   NOT NULL,
    rule_application_id     uuid   NOT NULL REFERENCES rule_applications (id),
    position                int    NOT NULL,
    imported_transaction_id uuid   NOT NULL,
    transaction_id          uuid   NOT NULL,
    previous_category_id    uuid,
    previous_source         text   CHECK (previous_source IN ('RULE', 'LEARNED', 'MANUAL')),
    previous_rule_ids       uuid[] NOT NULL,
    applied_category_id     uuid   NOT NULL,
    outcome                 text   NOT NULL CHECK (outcome IN ('APPLIED', 'RESTORED', 'SKIPPED_CHANGED',
                                                               'SKIPPED_REVERSED', 'SKIPPED_CLOSED_MONTH')),
    PRIMARY KEY (rule_application_id, position),
    CONSTRAINT rule_application_items_previous_has_source
        CHECK ((previous_category_id IS NULL) = (previous_source IS NULL))
);

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['rule_applications', 'rule_application_items'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format($p$CREATE POLICY household_isolation ON %I
            USING (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid)
            WITH CHECK (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid)$p$, t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO wa_app', t);
    END LOOP;
END
$$;
