# 01: Rename Payee to Party across Ledger and Ingestion

**What to build:** rename the name on a Transaction and an Imported transaction from Payee to **Party**, everywhere, contract included. Behaviour doesn't change: an Imported transaction's Party is still the bank's payee column. This clears the way for ticket 02, which adds the other columns and the real rule. Spec: `../spec.md`, "Contract", "Ledger", "Database" and "Delivery".

**Blocked by:** —

**Status:** resolved

- [x] Contract: `payee` becomes `party` on `Transaction`, `CashTransactionCreation` (and any cash Transfer request carrying it), `ImportedTransaction` and `ParsedStatementRow`, with the spec's description. Operation descriptions saying "description and payee" say "description and Party"
- [x] `CsvColumns.payee` stays: it names the bank's column
- [x] Ledger: `Payee` becomes `Party` in the Transaction state, commands, events (`json:"party,omitempty"`), `TransactionDetail`, the cash, Transfer, correction and reversal paths, and the HTTP adapters
- [x] Ingestion: the Imported transaction's name on the read model, the app layer and the HTTP adapters becomes `Party`. The parsed row's field and the Statement import event's raw value stay `Payee` (they're the bank's column)
- [x] `wiring/ledgerport.go` passes `Party`
- [x] New migration: rename `payee` to `party` on the Ledger's `transactions` table and on `imported_transactions`. No backfill, no upcaster (no data to keep)
- [x] `make generate`, with the generated ogen code and the Bruno collection (`record-cash-transaction`, `accept-imported-transaction` and any other request using `payee`) committed
- [x] Existing tests renamed to assert `party`. `grep -ri payee internal api` finds only the bank column (`CSVMapping.Payee`, `CsvColumns.payee`, the parsed row and the import event's raw value)
- [x] `make lint` and `make test-integration` pass
- [x] Not tagged: `v0.12.0` goes on ticket 02's merge commit
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

2026-11-28, implementation notes (branch `party-rename`):

- **Ingestion's split:** the bank's column keeps `Payee` in `CSVMapping`, `StatementRow`, the `ImportRow` command and the `TransactionImported` event (`json:"payee"`). `ImportedTransactionState.Party` is folded from the event's `Payee`; ticket 02 replaces that with the rule over the three bank names.
- **Ledger:** a plain rename. The Transaction events now write `json:"party"`. The fold's schema version isn't bumped: the state's shape is unchanged, and a rebuild from old local events would lose the name.
- **Migration:** `000027_party.up.sql` renames `payee` to `party` on `ledger_transactions` and `imported_transactions`.
- **Contract:** the `party` descriptions on `ImportedTransaction` and `ParsedStatementRow` say "for now, the bank's payee column"; ticket 02 rewrites them.
- **Left for ticket 03:** `internal/ingestion/CONTEXT.md` (the Rule example) and `docs/architecture/consistency.md` still say "payee".
- `make lint-go lint-api`, `make test` and `make test-integration` pass. Not committed yet.
