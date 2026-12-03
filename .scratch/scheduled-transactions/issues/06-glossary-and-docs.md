# 06: Glossary, consistency, context map and ADR-0029

**What to build:** bring the domain docs in line with what 01–05 built, and record the periodic sweep as an ADR. Spec: `../spec.md`, "Documentation".

**Blocked by:** 05

**Status:** ready-for-agent

- [ ] `internal/planning/CONTEXT.md`:
  - **Scheduled transaction** reshaped: a Category or a Counterpart Account, terms from a date, an end;
  - new entries **Occurrence**, **Skipped**, **Scheduled Transfer** and **Overdue**, each with an `_Avoid_` line;
  - **Forecast** updated: per Account and the Household total, from the booked balance, computed when read.
- [ ] `internal/sharedkernel/CONTEXT.md`: check Match against the code. Planning owns Occurrence Matches, as the Ledger owns Transfer Matches
- [ ] `CONTEXT-MAP.md`:
  - Ledger → Planning: `transaction.reversed` (`planning.occurrence-unmatch`);
  - Planning ← Ledger, Ingestion (immediate): Accounts, balances, candidates and pending rows;
  - Ledger ← Planning (immediate, through `TransactionAnnotations`): the Match badge;
  - replace "will also update Forecasts and trigger Match suggestions" with what was built.
- [ ] `docs/architecture/consistency.md`: check every row 01–05 added, and the deferred unmatch on Reverse Transaction
- [ ] ADR-0029: time-driven work runs as an hourly worker sweep, made idempotent through name-based stream IDs. It covers why there's no per-Occurrence timer or external cron, and that "today" is the UTC date
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
