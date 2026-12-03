-- Planning: the ScheduledTransaction fold (ADR-0011), which is also the
-- scheduled_transactions read model (.scratch/scheduled-transactions,
-- ticket 01). One stream per Scheduled transaction, its ID a UUIDv7.
-- schedule is domain.Schedule as JSON: its terms, sorted by from date, and
-- its end date. Occurrences are worked out from it when read, never stored
-- one by one. settlements are its Matched and Skipped Occurrences as JSON
-- (from ticket 03), and ever_settled stays true once one was recorded, even
-- if it was undone, since that refuses a delete. A deleted Scheduled
-- transaction keeps its row, marked deleted. counterpart_account_id is the
-- Counterpart Account of a Scheduled Transfer (from ticket 02).
-- Household-scoped: household_id, forced row-level security and the
-- standard policy (ADR-0014).
CREATE TABLE scheduled_transactions (
    household_id           uuid    NOT NULL,
    stream_id              uuid    PRIMARY KEY,
    account_id             uuid    NOT NULL,
    counterpart_account_id uuid,
    name                   text    NOT NULL,
    currency               text    NOT NULL,
    schedule               jsonb   NOT NULL,
    matching_window_days   int     NOT NULL,
    settlements            jsonb   NOT NULL DEFAULT '[]',
    ever_settled           boolean NOT NULL DEFAULT false,
    deleted                boolean NOT NULL DEFAULT false,
    version                bigint  NOT NULL,
    schema_version         int     NOT NULL
);

CREATE INDEX scheduled_transactions_household_idx ON scheduled_transactions (household_id, account_id);

ALTER TABLE scheduled_transactions ENABLE ROW LEVEL SECURITY;
ALTER TABLE scheduled_transactions FORCE ROW LEVEL SECURITY;

CREATE POLICY household_isolation ON scheduled_transactions
    USING (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid)
    WITH CHECK (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE ON scheduled_transactions TO wa_app;
