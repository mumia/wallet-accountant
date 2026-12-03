# 04: Forecast

**What to build:** the 12-month daily Forecast per Account and for the Household, computed when read, with the lowest point and the pending note. Spec: `../spec.md`, "Forecast", "Views and commands" and "Contract".

**Blocked by:** 03

**Status:** ready-for-agent

- [ ] A pure forecast function, table-tested. It takes the starting balances and the unsettled, unsuggested Occurrences, and returns each Account's daily series from today to the same day 12 months later, plus the lowest point (the first of equal lows)
- [ ] `DUE` and `OVERDUE` Occurrences land today. A Scheduled Transfer subtracts on its Account and adds on its Counterpart Account. It uses the expected amount, never the tolerance
- [ ] Starting balances are today's booked `Account.balance`, read through the Ledger port. An Account awaiting its first Statement import has no `balance` and no series
- [ ] The Household total: Base-currency Accounts added up day by day, every kind included. Accounts in other currencies are listed in `not_converted`
- [ ] The pending note: a new Ingestion query port giving each Account's pending Imported transactions (count, money in, money out)
- [ ] `getForecast`
- [ ] Tests: the spec's Forecast list
- [ ] No `consistency.md` row: the Forecast is a read. The new Ingestion port goes into `CONTEXT-MAP.md` in 06
- [ ] `make generate`, `make lint` and `make test-integration` pass
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
