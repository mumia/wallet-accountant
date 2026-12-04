# 04: Forecast

**What to build:** the 12-month daily Forecast per Account and for the Household, computed when read, with the lowest point and the pending note. Spec: `../spec.md`, "Forecast", "Views and commands" and "Contract".

**Blocked by:** 03

**Status:** resolved

- [x] A pure forecast function, table-tested. It takes the starting balances and the unsettled, unsuggested Occurrences, and returns each Account's daily series from today to the same day 12 months later, plus the lowest point (the first of equal lows)
- [x] `DUE` and `OVERDUE` Occurrences land today. A Scheduled Transfer subtracts on its Account and adds on its Counterpart Account. It uses the expected amount, never the tolerance
- [x] Starting balances are today's booked `Account.balance`, read through the Ledger port. An Account awaiting its first Statement import has no `balance` and no series
- [x] The Household total: Base-currency Accounts added up day by day, every kind included. Accounts in other currencies are listed in `not_converted`
- [x] The pending note: a new Ingestion query port giving each Account's pending Imported transactions (count, money in, money out)
- [x] `getForecast`
- [x] Tests: the spec's Forecast list
- [x] No `consistency.md` row: the Forecast is a read. The new Ingestion port goes into `CONTEXT-MAP.md` in 06
- [x] `make generate`, `make lint` and `make test-integration` pass
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

- 2026-12-04, implementation notes:
  - Domain (`internal/planning/domain/forecast.go`): `Forecast` (per Account series from the starting balances and the `Projected` Occurrences) and `Total`, table-tested in `forecast_test.go`.
  - App (`internal/planning/app/forecast.go`): `Forecasts.Get` reads the Base currency (Households), the Accounts and balances (`LedgerAccounts.Accounts`, new, served by the Ledger's new `Accounts.ListIn`), the pending note (new Planning `Ingestion` port, served by Ingestion's `ImportedTransactions.PendingTotals`), and leaves out settled and suggested Occurrences through the same `suggestionsFor` as the Occurrence lists.
  - HTTP: `getForecast` (`GET …/forecast`, new `Forecast` tag), `ForecastHandler`. Integration tests in `forecast_integration_test.go`.
  - Decisions are in a comment on the spec ("2026-12-04, ticket 04").
  - `make generate`, `make lint` and `make test-integration` pass.
