# 05: Glossary, consistency and context-map updates

**What to build:** bring the domain docs in line with what 01–04 built. Spec: `../spec.md`, "Documentation".

**Blocked by:** 04

**Status:** resolved

- [x] `internal/ingestion/CONTEXT.md`: **Rule** reshaped (named, enabled or disabled, conditions all of which hold, no ordering, conflicts shown); new **Category suggestion**, **Category source** and **Rule application** entries with `_Avoid_` lines; **Accepted** says the source is recorded. Add **Conflict** only if the code and UI need it as a term
- [x] `CONTEXT-MAP.md`: Ledger → Ingestion covers `changeTransaction` marking the source Manual; Ingestion → Ledger covers retroactive recategorisation and undo
- [x] `docs/architecture/consistency.md`: check that every Rule command, preview and undo row from 01–04 is there and accurate
- [x] ADR-0027: read it again against the code, and amend it only if the code shows it's wrong
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-01, ticket 05:
  - **Conflict** added as a term: ticket 06 asks the UI to show one, and the code names it (`domain.Suggest`). Its entry tells it apart from a Suspected duplicate, whose _Avoid_ list already has "conflict".
  - `consistency.md`: the 01–04 rows were already there and match the code, except List imported transactions, which left out the similar step (ticket 02). Now added.
  - ADR-0027 matches the code; not amended.
  - Two spec wordings differ from the code, noted on the spec, not changed.
