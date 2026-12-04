-- Planning: the occurrence_settlements read model
-- (.scratch/scheduled-transactions, ticket 03). One row per Matched or
-- Skipped Occurrence, saved with the ScheduledTransaction fold, which keeps
-- the same settlements as JSON. An Occurrence is identified by its
-- Scheduled transaction and its date. transaction_id names the
-- Transaction a MATCHED Occurrence is Matched to, and is unique among
-- them, so one Transaction never Matches two Occurrences, even when two
-- confirms race. It is a row per Match, not a column on the Occurrence, so
-- partial payments can come later (Q19). The Ledger's Transaction reads
-- show the Match badge from it, and the planning.occurrence-unmatch handler
-- finds the Occurrence a reversed Transaction was Matched to.
-- Household-scoped: household_id, forced row-level security and the
-- standard policy (ADR-0014).
CREATE TABLE occurrence_settlements (
    household_id             uuid NOT NULL,
    scheduled_transaction_id uuid NOT NULL,
    date                     date NOT NULL,
    kind                     text NOT NULL CHECK (kind IN ('MATCHED', 'SKIPPED')),
    transaction_id           uuid,
    PRIMARY KEY (scheduled_transaction_id, date),
    CHECK ((kind = 'MATCHED') = (transaction_id IS NOT NULL))
);

CREATE INDEX occurrence_settlements_household_idx
    ON occurrence_settlements (household_id, scheduled_transaction_id, date);

CREATE UNIQUE INDEX occurrence_settlements_transaction_key
    ON occurrence_settlements (transaction_id) WHERE kind = 'MATCHED';

ALTER TABLE occurrence_settlements ENABLE ROW LEVEL SECURITY;
ALTER TABLE occurrence_settlements FORCE ROW LEVEL SECURITY;

CREATE POLICY household_isolation ON occurrence_settlements
    USING (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid)
    WITH CHECK (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE, DELETE ON occurrence_settlements TO wa_app;
