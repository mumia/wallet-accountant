# 05: Missing-payment Notifications

**What to build:** the hourly worker sweep that raises one `MISSING_PAYMENT` Notification per overdue Occurrence. This is the codebase's first time-driven work. Spec: `../spec.md`, "Missing-payment Notifications" and "Contract". Its merge commit is tagged **`v0.15.0`**.

**Blocked by:** 04

**Status:** resolved

- [x] A small periodic runner in `internal/platform` for the `worker` run mode (and `all`): it runs at start and then every hour, stops with the worker's context, and is configurable for tests. Keep it generic. ADR-0029 is written in 06
- [x] The `planning.missing-payments` sweep:
  1. List Households in instance scope.
  2. In each Household's scope, find `OVERDUE` Occurrences that:
     - have no suggested Match;
     - are dated on or after the day their term was recorded (from the event's time).
  3. Raise one Notification for each through the Households `NotificationRaiser`.
- [x] Idempotency: the Notification's stream ID is a UUIDv5 of the Scheduled transaction's ID and the Occurrence date. `ErrNotificationAlreadyRaised` is ignored. One Household's failure doesn't stop the others
- [x] The Households Notification domain gets the `missing_payment` kind with `scheduled_transaction_id`, `account_id`, `occurrence_date`, `expected_amount` and `name`. The contract's `Notification` gets `MISSING_PAYMENT` and those fields
- [x] Tests: the spec's Sweep list (one per overdue Occurrence, none for a suggested one or for history, a second run raises nothing, RLS)
- [x] `docs/architecture/consistency.md`: a row for the sweep (there's no command, so it's triggered by time)
- [x] `make generate`, `make lint` and `make test-integration` pass
- [x] Tag the merge commit `v0.15.0` with upgrade notes: the contract is additive, and the worker now runs an hourly sweep
- [x] Don't change the spec's shape: anything that seems wrong is a comment on the spec

## Comments

### 2026-12-04, built

- Built on `scheduled-transactions-05-missing-payment-notifications`, branched from ticket 04's branch. Decisions made while building it are under "2026-12-04, ticket 05" in the spec's Comments.
- **Left for the merge:** tag the merge commit `v0.15.0` with these upgrade notes:
  - **The contract is additive.** `Notification` gains the `MISSING_PAYMENT` kind and its fields (`scheduled_transaction_id`, `account_id`, `occurrence_date`, `expected_amount`, `name`); its `notification_id` may be a UUIDv5. `v0.15.0` can be deployed ahead of the UI.
  - **The worker now runs an hourly sweep**, `planning.missing-payments`, at start and then every hour. It now also connects as `wa_app` (`WA_DATABASE_URL`, which every container already gets). Several worker replicas are safe: a Notification's ID is name-based, and racing raises meet on its stream version.
  - **Migration `000037`** adds the Notification columns and rebuilds the list's index. On first start, the sweep raises a Notification for each Occurrence already Overdue that was dated on or after the day its term was recorded.

### 2026-12-05, merged

- Merged in #76; the merge commit is tagged `v0.15.0` with the upgrade notes above.
