-- Planning: Budget actuals (.scratch/budgets, ticket 01), written by the
-- deferred handler planning.budget-actuals from the Ledger's Transaction
-- events (ADR-0013). One row per Posting on a Category (Internal ones
-- included: Transfer legs and Opening balances never count toward a Budget,
-- but Uncategorised is shown), in its Transaction-date month (the first
-- day), with the amount as the Account sees it: positive is money in.
-- original_transaction_id is the Transaction a reversal reverses, or the
-- Transaction itself, so a reversal nets out with its original. Rows are
-- kept per leaf Category and rolled up under the current tree when read.
-- Household-scoped: household_id, forced row-level security and the
-- standard policy (ADR-0014).
CREATE TABLE budget_actual_postings (
    household_id            uuid    NOT NULL,
    transaction_id          uuid    NOT NULL,
    posting                 int     NOT NULL,
    original_transaction_id uuid    NOT NULL,
    category_id             uuid    NOT NULL,
    month                   date    NOT NULL CHECK (extract(day FROM month) = 1),
    currency                text    NOT NULL,
    amount                  numeric NOT NULL,
    -- Also the index on transaction_id that transaction.categoryset uses.
    PRIMARY KEY (transaction_id, posting)
);

-- The month and year views.
CREATE INDEX budget_actual_postings_month_idx ON budget_actual_postings (household_id, month);

ALTER TABLE budget_actual_postings ENABLE ROW LEVEL SECURITY;
ALTER TABLE budget_actual_postings FORCE ROW LEVEL SECURITY;

CREATE POLICY household_isolation ON budget_actual_postings
    USING (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid)
    WITH CHECK (household_id = NULLIF(current_setting('app.household_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE ON budget_actual_postings TO wa_app;
