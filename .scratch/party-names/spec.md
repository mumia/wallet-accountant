# Spec: Party, and the bank's payer and merchant names

Status: ready-for-agent

Some banks put up to three names on a statement row: a **payer**, a **payee** and a **merchant**. Today a CSV mapping reads only a payee column, and the Ledger calls the name on a Transaction its **Payee**, which suggests money going out even on a salary row. This spec keeps all three names exactly as the bank sent them, and names the one that matters, *who was on the other side*, the **Party**. It was decided with the user on 2026-11-28.

This spec covers only the backend. The last ticket writes a hand-off note for `../wallet-accountant-ui`. The contract change is **breaking** for the UI (see "Delivery").

## Problem Statement

A Household member reviewing an imported row sees only the payee column, if the mapping has one. On banks that also send a payer and a merchant, that's often the wrong name:
- On money coming in, the payee is the member themselves (or empty), and the payer, the one who actually paid, is dropped.
- On a card payment, the payee is often a payment processor (`SUMUP *CAFE LUA`, `PAYPAL EUROPE`), while the merchant column has the shop's real name.

Rules (the next feature) will match on this name, so a poor name now means poor Rules later. And "Payee" is the wrong word for a name that can be on either side of the money.

## Solution

**Keep what the bank sent.** A CSV mapping can name a `payer` and a `merchant` column next to `payee`, each optional. Every Imported transaction keeps the three values, trimmed, as they were in the file.

**Derive the Party.** From those three values, Ingestion works out the **Party**, the person or business on the other side of the row. It takes the first value that isn't empty:
1. `merchant`;
2. the value for the money's direction: `payee` when money goes out (negative amount), `payer` when it comes in (positive amount);
3. the other of `payer` and `payee`;
4. empty.

A zero amount counts as money going out.

**The Ledger knows only the Party.** Accepting a row, with a Category or as a Transfer leg, gives the Ledger Transaction the row's Party. There's no override at Accept. A cash Transaction's Party is free text the member types in, as the payee was.

**Payee becomes Party everywhere.** Domain, events, read models, the API and Bruno. Only the raw bank column keeps the word "payee", because that's what the bank calls it. There's no data to keep, so nothing is migrated or upcast.

## User Stories

1. As a member, I want my CSV mapping to read my bank's payer and merchant columns, so that no name the bank sent is lost.
2. As a member, I want an incoming row to show who paid me, so that I can tell a salary from a refund without opening the file.
3. As a member, I want a card payment to show the shop's name and not the payment processor's, so that I recognise it at a glance.
4. As a member, I want to see all the names the bank sent next to the derived one, so that I can tell where the name came from.
5. As a member, I want the mapping test to show the names and the derived Party for each row, so that I can check my mapping before saving it.
6. As a member, I want the Transaction I Accept to carry the same name I saw on the row, so that the Ledger and the review screen agree.
7. As a member, I want a cash Transaction to take a Party the same way, so that a name means the same thing on every Account.

## Implementation Decisions

### Contract

Ticket 01 renames `payee` to `party`. Ticket 02 adds the new columns and `bank_names`. Each ticket writes its part into `api/openapi.yaml`. Neither may change the shape below without a comment on this spec.

- **`party`** (string, optional, left out when empty) replaces **`payee`** on:
  - `Transaction` ("The person or business on the other side, whichever way the money moved");
  - `CashTransactionCreation` (and every cash Transfer request that takes one);
  - `ImportedTransaction` (the derived Party);
  - `ParsedStatementRow` (the derived Party, in the mapping test).
- **`bank_names`** (object, optional) on `ImportedTransaction` and `ParsedStatementRow`: `{ payer, payee, merchant }`, each an optional string, left out when empty. The whole object is left out when all three are empty. Description: "The names exactly as the bank's file gave them".
- **`CsvColumns`** gains optional `payer` and `merchant` columns, next to `payee`, with the same column shape. Any combination of the three is valid.
- Descriptions that say "description and payee" (`acceptImportedTransaction`, the Transfer and suggestion operations, `CsvColumns`) say "description and Party" and, for mappings, list the new columns.
- The suggestions read (`TransferSuggestionList`) carries `party` through the `Transaction` and `ImportedTransaction` schemas. Nothing else changes.

There are no new operations and no new problem types.

**Version:** both tickets are breaking. The merge commit of ticket 02 is tagged **`v0.12.0`**. Ticket 01 isn't tagged, so the UI pins one version that has both changes.

### Ingestion

- **Mapping:** `CSVMapping` gains `Payer` and `Merchant` columns, optional like `Payee`. Validation treats them as it treats `Payee`: unique among the mapped columns, otherwise free.
- **Parsing:** `StatementRow` (`statementfile.go`) reads `Payer`, `Payee` and `Merchant`, each trimmed. A value that's only whitespace is empty.
- **The Party rule** is a pure domain function over the three names and the amount's sign, next to the row types, with its own unit tests. It's the only place the rule exists.
- **Events** record only the bank's values: the Statement import event's row carries `payer`, `payee` and `merchant` (each `omitempty`). The derived Party is **not** in the event, so a change to the rule never contradicts history.
- **Read model:** `imported_transactions` has `bank_payer`, `bank_payee`, `bank_merchant` and `party`. The projection fills `party` with the rule when it writes the row. If the rule ever changes, the projection is rebuilt.
- **Accept** passes the row's Party to the Ledger in place of today's payee. The Transfer leg and pair-Accept paths do the same for both rows.
- **Unchanged:** Suspected duplicate detection and Transfer suggestions ignore every name.

### Ledger

- `Payee` becomes `Party` on the Transaction's state, commands, events (`json:"party,omitempty"`), the `transactions` read model, `TransactionDetail`, and every app and HTTP adapter that maps it (cash Transactions, cash Transfers, corrections, reversals).
- The Ledger never sees the raw bank names. `wiring/ledgerport.go` passes `Party` across.

### Database

- One new migration (after `000026_transfers`), not an edit of an applied one:
  - ticket 01: rename `payee` to `party` on the Ledger's `transactions` table and on `imported_transactions`;
  - ticket 02: add `bank_payer`, `bank_payee` and `bank_merchant` (`text NOT NULL DEFAULT ''`) to `imported_transactions`.
- No backfill: there's no data to keep (decided by the user). Local clusters with old events are reset.

### Documentation

Ticket 03:
- **`internal/ingestion/CONTEXT.md`:** a **Party** entry (the other party, derived from the bank's payer, payee and merchant by the rule above), a **Bank names** entry (the names as the file gave them), `_Avoid_: Payee (except for the bank's column), counterparty, merchant (except for the bank's column)`. The Rule example becomes "party contains MERCADONA → Groceries".
- **`internal/ledger/CONTEXT.md`:** a **Party** entry: "The person or business on the other side of a Transaction, whichever way the money moved. Typed in for cash Transactions; given by Ingestion for imported ones." `_Avoid_: Payee, counterparty` (too close to Counterpart Account).
- Any doc that says "payee" for the Ledger's name (`docs/architecture/consistency.md`, ADRs where a mention is descriptive and not historical) says "Party". ADR text that records a past decision isn't rewritten.

### Delivery

- **Planned tickets:**
  - 01: rename Payee to Party across both contexts, contract included (behaviour unchanged: the Party is the bank's payee column);
  - 02: the payer and merchant columns, `bank_names`, the Party rule; tag `v0.12.0`;
  - 03: glossary and doc updates;
  - 04: UI hand-off note.
- **Order:** 01 → 02 → 04. 03 any time after 01.
- **Breaking for the UI.** Every `payee` the UI reads or sends becomes `party`, and the label becomes "Other party". Don't deploy `v0.12.0` to the local cluster ahead of the UI change. Production isn't running yet.

## Testing Decisions

- **What a good test checks:** behaviour through the public interface. Domain tests for the Party rule and the parser. Decider tests through `Decide`/`Evolve` (`decidertest`). Application behaviour through HTTP integration tests (`apitest`, testcontainers PostgreSQL), with ogen validating every response against the contract.
- **The Party rule** (table test):
  - merchant set: merchant, whatever the direction and the other names;
  - money out, payer and payee set: payee;
  - money in, payer and payee set: payer;
  - money out, only payer set: payer (fallback);
  - money in, only payee set: payee (fallback);
  - zero amount: as money out;
  - only whitespace everywhere: empty.
- **Parser:** a mapping with all three columns reads and trims them. A mapping with none leaves them empty. A mapping naming one column twice is refused, as today.
- **HTTP tests:**
  - **Mapping test:** a file with payer, payee and merchant columns shows `bank_names` and the derived `party` per row. A file with none shows neither.
  - **Import and list:** an incoming row shows the payer as `party`; a card row shows the merchant; `bank_names` holds all three values.
  - **Accept:** the Ledger Transaction's `party` equals the row's `party`, with a Category, as a Transfer leg alone, and in a pair Accept (both legs).
  - **Cash:** `recordCashTransaction` with `party` stores and returns it.
  - **Mapping round trip:** saving and reading a mapping keeps `payer` and `merchant`.
- **Prior art:** the existing payee assertions in the mapping-test, import, Accept and cash Transaction tests, which ticket 01 renames.

## Out of Scope

- **Rules:** which names a Rule matches on is decided when Rules are specified (item 1 of `next-steps.md`).
- **Changing the Party:** no override at Accept, and no aliases ("AMZN MKTP ES*2K4" → "Amazon"). Rules, or a later alias feature, clean names up for every row at once. A wrong Party is fixed by reversing and Accepting again, as today.
- **Names inside the description,** for banks that have no name columns.
- **Using names for Suspected duplicates or Transfer suggestions.**
- **Reports by Party** (Planning).
- **The UI.** Ticket 04 writes the hand-off note.

## Further Notes

- **Decided in the grilling on 2026-11-28:**
  - payer and payee depend on the money's direction, and merchant is a cleaner name for the other party (Q1);
  - the names are for Rules, for display, and to keep what the bank sent (Q2);
  - raw names on the Imported transaction, one name in the Ledger (Q3);
  - no old data to keep (Q4);
  - Rules matching decided with Rules (Q5);
  - the Party rule: merchant, then by direction, then the other, then empty (Q6);
  - no override at Accept (Q7);
  - the generic name is **Party**, "Other party" in the UI, only for the derived name; the raw columns keep the bank's words; renamed everywhere (Q8);
  - `party` plus `bank_names: { payer, payee, merchant }` in the API (Q9);
  - raw names in the event, derived Party in the read model (Q10);
  - each column optional, values trimmed, names ignored by duplicates and suggestions (Q11);
  - no ADR (Q12).
