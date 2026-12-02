-- Planning: the Budget fold (ADR-0011), which is also the budgets read
-- model (.scratch/budgets, ticket 01). One Budget per root Category: its
-- stream's ID is a name-based UUID of the Category's (app.BudgetStreamID),
-- since the Category's own stream already has the Category's ID. plan is
-- domain.Plan as JSON, its changes sorted by month. A Category whose plan
-- is empty has no Budget.
-- Household-scoped: household_id, forced row-level security and the
-- standard policy (ADR-0014).
CREATE TABLE budgets (
    household_id   uuid   NOT NULL,
    stream_id      uuid   PRIMARY KEY,
    category_id    uuid   NOT NULL UNIQUE,
    plan           jsonb  NOT NULL,
    version        bigint NOT NULL,
    schema_version int    NOT NULL
);

CREATE INDEX budgets_household_idx ON budgets (household_id);

ALTER TABLE budgets ENABLE ROW LEVEL SECURITY;
ALTER TABLE budgets FORCE ROW LEVEL SECURITY;

CREATE POLICY household_isolation ON budgets
    USING (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid)
    WITH CHECK (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE ON budgets TO wa_app;
