# 02: The bank's payer and merchant names, and the Party rule

**What to build:** let a CSV mapping read `payer` and `merchant` columns next to `payee`, keep all three on every Imported transaction as **bank names**, and derive its **Party** with the spec's rule. Spec: `../spec.md`, "Solution", "Contract", "Ingestion", "Database" and "Testing Decisions".

**Blocked by:** 01

**Status:** resolved

- [x] Contract: `CsvColumns` gains optional `payer` and `merchant`. `ImportedTransaction` and `ParsedStatementRow` gain `bank_names: { payer, payee, merchant }`, each optional and left out when empty, the whole object left out when all three are empty
- [x] `CSVMapping` gains `Payer` and `Merchant`. Validation treats them like `Payee`. The mapping round trip (save, read) keeps them
- [x] The parser reads the three columns, trimmed. Only whitespace counts as empty
- [x] The Party rule as one pure domain function (names + amount sign): merchant; then payee for money out, payer for money in; then the other; then empty. Zero counts as money out. Table-tested as listed in the spec
- [x] The Statement import event's row carries `payer`, `payee` and `merchant` (`omitempty`), and **not** the Party
- [x] New migration: `bank_payer`, `bank_payee`, `bank_merchant` (`text NOT NULL DEFAULT ''`) on `imported_transactions`. The projection writes them and fills `party` with the rule
- [x] The mapping test fills `bank_names` and `party` per row with the same rule
- [x] Accept (with a Category, as a Transfer leg alone or Matched, and both rows of a pair Accept) gives the Ledger the row's Party
- [x] Suspected duplicates and Transfer suggestions still ignore every name (a test that rows differing only in names are still Suspected duplicates)
- [x] HTTP tests from the spec: mapping test, import and list, Accept, mapping round trip
- [x] `make generate`, with the generated ogen code and the Bruno collection (`create-connection`, `save-csv-mapping`, `test-csv-mapping`) committed
- [x] `make lint` and `make test-integration` pass
- [ ] After merge: annotated tag `v0.12.0` on the merge commit
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-11-28, implementation notes:
  - The rule is `domain.BankNames.Party(amount)` in `internal/ingestion/domain/party.go`; it also treats a whitespace-only name as empty, so the spec's "only whitespace everywhere" case holds even without the parser's trim.
  - `StatementRow`, `ImportRow` and the Imported transaction's state carry the names as one `BankNames` value (the parsed row's `Payee` field is gone). The event keeps flat `payer`, `payee`, `merchant` fields; the state's `Party` is derived in `Evolve`, so the fold store (the read model) writes it.
  - `CSVMapping.Payer` and `Merchant` are `omitzero` in JSON, so mappings saved before this change read back unchanged.
  - Migration `000028_bank_names`.
  - The HTTP tests are in `party_integration_test.go`. An Account's Transaction list doesn't show `party`, so the Accept tests read the Ledger Transaction's Party from its reversal, which copies it (ADR-0018). `addStatementAccount` gained a variant, `addMappedStatementAccount`, that takes a mapping, for the pair Accept test.
  - The tag `v0.12.0` is still to be made, on the merge commit.

