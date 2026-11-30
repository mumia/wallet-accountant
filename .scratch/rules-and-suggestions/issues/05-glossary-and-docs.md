# 05: Glossary, consistency and context-map updates

**What to build:** bring the domain docs in line with what 01–04 built. Spec: `../spec.md`, "Documentation".

**Blocked by:** 04

**Status:** ready-for-agent

- [ ] `internal/ingestion/CONTEXT.md`: **Rule** reshaped (named, enabled or disabled, conditions all of which hold, no ordering, conflicts shown); new **Category suggestion**, **Category source** and **Rule application** entries with `_Avoid_` lines; **Accepted** says the source is recorded. Add **Conflict** only if the code and UI need it as a term
- [ ] `CONTEXT-MAP.md`: Ledger → Ingestion covers `changeTransaction` marking the source Manual; Ingestion → Ledger covers retroactive recategorisation and undo
- [ ] `docs/architecture/consistency.md`: check that every Rule command, preview and undo row from 01–04 is there and accurate
- [ ] ADR-0027: read it again against the code, and amend it only if the code shows it's wrong
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments
