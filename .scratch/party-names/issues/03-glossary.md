# 03: Glossary and docs: Party and bank names

**What to build:** bring the domain docs in line with the spec's language, so Rules (the next feature) is specified in terms of Party. Spec: `../spec.md`, "Documentation".

**Blocked by:** 01

**Status:** resolved

- [x] `internal/ingestion/CONTEXT.md`: a **Party** entry (derived from the bank names by the rule, in one sentence), a **Bank names** entry (payer, payee and merchant as the file gave them), and their `_Avoid_` lines
- [x] `internal/ingestion/CONTEXT.md`: the Rule example becomes "party contains MERCADONA → Groceries"
- [x] `internal/ledger/CONTEXT.md`: a **Party** entry ("The person or business on the other side of a Transaction, whichever way the money moved. Typed in for cash Transactions; given by Ingestion for imported ones."), `_Avoid_: Payee, counterparty`
- [x] `docs/architecture/consistency.md` and any other current doc that says "payee" for the Ledger's name says "Party". ADR text recording a past decision isn't rewritten
- [x] `CONTEXT-MAP.md` only if a relationship sentence mentions the payee
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-11-28, done: **Bank names** and **Party** entries in `internal/ingestion/CONTEXT.md` (after Imported transaction), the Rule example on `party`, a **Party** entry in `internal/ledger/CONTEXT.md` (under Transactions). `docs/architecture/consistency.md` had five "description and payee", all the Ledger's name, now "description and Party". No ADR mentions a payee, and neither does `CONTEXT-MAP.md`, so neither changed.
