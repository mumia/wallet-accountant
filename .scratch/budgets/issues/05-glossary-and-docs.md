# 05: Glossary, consistency and context-map updates

**What to build:** bring the domain docs in line with what 01–04 built. Spec: `../spec.md`, "Documentation".

**Blocked by:** 04

**Status:** resolved

- [x] `internal/planning/CONTEXT.md`: **Budget** reshaped (root Categories only, monthly or yearly, a recurring amount from a month, month overrides, "counts toward its root's Budget"); new **Recurring amount** and **Month override** entries with `_Avoid_` lines
- [x] `CONTEXT-MAP.md`: Ledger → Planning names `category.moved` and the Transaction events; Planning reads the Category tree through a Ledger query and the Base currency through Households
- [x] `docs/architecture/consistency.md`: check every Budget row from 01–04, and the existing "Budget actuals" mentions against the handler
- [x] ADR-0028: read it again against the code, and amend it only if the code shows it's wrong
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-02, implementation notes:
  - `internal/planning/CONTEXT.md`: **Budget** reshaped (root Categories only, monthly or yearly, switching from a January, Recurring amounts and Month overrides, counts toward its root's Budget, merged on move, not locked by Month close, no rollover); new **Recurring amount** and **Month override** entries.
  - `CONTEXT-MAP.md`: Ledger → Planning names `transaction.recorded`, `transaction.categoryset` and `category.moved` with their handlers; a new Planning ← Ledger, Households line for the Category tree and Base currency queries.
  - `docs/architecture/consistency.md`: no change needed. The Change Budget, Set and Clear override and Move Category rows match the code (ports used, tree not locked, refusals, the merge's skips). The "Budget actuals" mentions match `planning.budget-actuals`: it reacts to `transaction.recorded` and `transaction.categoryset`, so recording, Accepting, reversing and recategorising affect actuals. Transfer legs and Opening balances are stored but never count, which the "—" and "(not for legs)" entries already say. One small thing for the record: a Transaction with no Transaction date counts in its Booking date's month (`ledgerapp.TransactionRecordedIn`).
  - ADR-0028 amended in two places where the code differs: nothing merges when the parent's root is now the moved Category itself, and December's remainder only goes up to the horizon decided in ticket 04.
