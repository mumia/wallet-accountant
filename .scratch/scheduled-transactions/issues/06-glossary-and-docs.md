# 06: Glossary, consistency, context map and ADR-0029

**What to build:** bring the domain docs in line with what 01–05 built, and record the periodic sweep as an ADR. Spec: `../spec.md`, "Documentation".

**Blocked by:** 05

**Status:** resolved

- [x] `internal/planning/CONTEXT.md`:
  - **Scheduled transaction** reshaped: a Category or a Counterpart Account, terms from a date, an end;
  - new entries **Occurrence**, **Skipped**, **Scheduled Transfer** and **Overdue**, each with an `_Avoid_` line;
  - **Forecast** updated: per Account and the Household total, from the booked balance, computed when read.
- [x] `internal/sharedkernel/CONTEXT.md`: check Match against the code. Planning owns Occurrence Matches, as the Ledger owns Transfer Matches
- [x] `CONTEXT-MAP.md`:
  - Ledger → Planning: `transaction.reversed` (`planning.occurrence-unmatch`);
  - Planning ← Ledger, Ingestion (immediate): Accounts, balances, candidates and pending rows;
  - Ledger ← Planning (immediate, through `TransactionAnnotations`): the Match badge;
  - replace "will also update Forecasts and trigger Match suggestions" with what was built.
- [x] `docs/architecture/consistency.md`: check every row 01–05 added, and the deferred unmatch on Reverse Transaction
- [x] ADR-0029: time-driven work runs as an hourly worker sweep, made idempotent through name-based stream IDs. It covers why there's no per-Occurrence timer or external cron, and that "today" is the UTC date
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

### 2026-12-04, built

- Built on `scheduled-transactions-06-glossary-and-docs`, branched from ticket 05's branch.
- **`consistency.md`, checked against the code:** row 39's Deferred cell said a Matched pair of legs is always reversed together, which is wrong between two statement Accounts (see the spec's "2026-12-04, ticket 06" comment). Smaller fixes:
  - row 49: an interval or a day of 0 counts as not given;
  - row 53: a retried confirm naming another Transaction is refused with `OCCURRENCE_SETTLED`;
  - rows 54–55: the 404 comes from reading the Scheduled transaction, not from the Decider, and nothing is saved when nothing is recorded;
  - row 57: an empty list is a 400, and an unexpected error fails the request while earlier items stay confirmed.
- **ADR-0029:** `docs/adr/0029-time-driven-work-as-hourly-idempotent-worker-sweeps.md`.

### 2026-12-05, merged

- Merged in #77.
