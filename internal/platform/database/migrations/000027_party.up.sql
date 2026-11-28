-- Ledger and Ingestion: the name on a Transaction and an Imported
-- transaction is its Party, the person or business on the other side,
-- whichever way the money moved (.scratch/party-names, ticket 01). There is
-- no data to keep, so nothing is backfilled or upcast.
ALTER TABLE ledger_transactions RENAME COLUMN payee TO party;

ALTER TABLE imported_transactions RENAME COLUMN payee TO party;
