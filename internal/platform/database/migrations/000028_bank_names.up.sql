-- Ingestion: an Imported transaction keeps the bank's payer, payee and
-- merchant names as the file gave them; its party is derived from them
-- when the row is written (.scratch/party-names, ticket 02). There is no
-- data to keep, so nothing is backfilled.
ALTER TABLE imported_transactions
    ADD COLUMN bank_payer    text NOT NULL DEFAULT '',
    ADD COLUMN bank_payee    text NOT NULL DEFAULT '',
    ADD COLUMN bank_merchant text NOT NULL DEFAULT '';
