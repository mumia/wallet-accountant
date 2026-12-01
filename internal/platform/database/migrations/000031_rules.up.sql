-- Ingestion: the Rule fold (ADR-0011), which is also the rules read model
-- (.scratch/rules-and-suggestions, ticket 03). A Rule suggests its Category
-- for the pending Imported transactions its conditions (jsonb) match. A
-- deleted Rule keeps its row, because Accepted rows' category_rule_ids may
-- still name it. Household-scoped: household_id, forced row-level security
-- and the standard policy (ADR-0014).
CREATE TABLE rules (
    household_id   uuid        NOT NULL,
    id             uuid        PRIMARY KEY,
    name           text        NOT NULL,
    -- The name as domain.Normalise writes it: what uniqueness and order
    -- compare.
    name_key       text        NOT NULL,
    enabled        boolean     NOT NULL,
    conditions     jsonb       NOT NULL,
    category_id    uuid        NOT NULL,
    deleted        boolean     NOT NULL,
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    version        bigint      NOT NULL,
    schema_version int         NOT NULL
);

-- A Rule's name is unique in its Household, ignoring case and accents,
-- among Rules that aren't deleted. The Rule fold store maps a violation to
-- rule-name-taken. It also serves listRules, by name.
CREATE UNIQUE INDEX rules_name_idx ON rules (household_id, name_key) WHERE NOT deleted;

ALTER TABLE rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE rules FORCE ROW LEVEL SECURITY;

CREATE POLICY household_isolation ON rules
    USING (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid)
    WITH CHECK (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE ON rules TO wa_app;
