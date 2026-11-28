# 02: The bank's payer and merchant names, and the Party rule

**What to build:** let a CSV mapping read `payer` and `merchant` columns next to `payee`, keep all three on every Imported transaction as **bank names**, and derive its **Party** with the spec's rule. Spec: `../spec.md`, "Solution", "Contract", "Ingestion", "Database" and "Testing Decisions".

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] Contract: `CsvColumns` gains optional `payer` and `merchant`. `ImportedTransaction` and `ParsedStatementRow` gain `bank_names: { payer, payee, merchant }`, each optional and left out when empty, the whole object left out when all three are empty
- [ ] `CSVMapping` gains `Payer` and `Merchant`. Validation treats them like `Payee`. The mapping round trip (save, read) keeps them
- [ ] The parser reads the three columns, trimmed. Only whitespace counts as empty
- [ ] The Party rule as one pure domain function (names + amount sign): merchant; then payee for money out, payer for money in; then the other; then empty. Zero counts as money out. Table-tested as listed in the spec
- [ ] The Statement import event's row carries `payer`, `payee` and `merchant` (`omitempty`), and **not** the Party
- [ ] New migration: `bank_payer`, `bank_payee`, `bank_merchant` (`text NOT NULL DEFAULT ''`) on `imported_transactions`. The projection writes them and fills `party` with the rule
- [ ] The mapping test fills `bank_names` and `party` per row with the same rule
- [ ] Accept (with a Category, as a Transfer leg alone or Matched, and both rows of a pair Accept) gives the Ledger the row's Party
- [ ] Suspected duplicates and Transfer suggestions still ignore every name (a test that rows differing only in names are still Suspected duplicates)
- [ ] HTTP tests from the spec: mapping test, import and list, Accept, mapping round trip
- [ ] `make generate`, with the generated ogen code and the Bruno collection (`create-connection`, `save-csv-mapping`, `test-csv-mapping`) committed
- [ ] `make lint` and `make test-integration` pass
- [ ] After merge: annotated tag `v0.12.0` on the merge commit
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments
