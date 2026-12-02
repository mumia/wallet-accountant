# 05: Glossary, consistency and context-map updates

**What to build:** bring the domain docs in line with what 01–04 built. Spec: `../spec.md`, "Documentation".

**Blocked by:** 04

**Status:** ready-for-agent

- [ ] `internal/planning/CONTEXT.md`: **Budget** reshaped (root Categories only, monthly or yearly, a recurring amount from a month, month overrides, "counts toward its root's Budget"); new **Recurring amount** and **Month override** entries with `_Avoid_` lines
- [ ] `CONTEXT-MAP.md`: Ledger → Planning names `category.moved` and the Transaction events; Planning reads the Category tree through a Ledger query and the Base currency through Households
- [ ] `docs/architecture/consistency.md`: check every Budget row from 01–04, and the existing "Budget actuals" mentions against the handler
- [ ] ADR-0028: read it again against the code, and amend it only if the code shows it's wrong
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
