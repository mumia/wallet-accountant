# 05: Missing-payment Notifications

**What to build:** the hourly worker sweep that raises one `MISSING_PAYMENT` Notification per overdue Occurrence. This is the codebase's first time-driven work. Spec: `../spec.md`, "Missing-payment Notifications" and "Contract". Its merge commit is tagged **`v0.15.0`**.

**Blocked by:** 04

**Status:** ready-for-agent

- [ ] A small periodic runner in `internal/platform` for the `worker` run mode (and `all`): it runs at start and then every hour, stops with the worker's context, and is configurable for tests. Keep it generic. ADR-0029 is written in 06
- [ ] The `planning.missing-payments` sweep:
  1. List Households in instance scope.
  2. In each Household's scope, find `OVERDUE` Occurrences that:
     - have no suggested Match;
     - are dated on or after the day their term was recorded (from the event's time).
  3. Raise one Notification for each through the Households `NotificationRaiser`.
- [ ] Idempotency: the Notification's stream ID is a UUIDv5 of the Scheduled transaction's ID and the Occurrence date. `ErrNotificationAlreadyRaised` is ignored. One Household's failure doesn't stop the others
- [ ] The Households Notification domain gets the `missing_payment` kind with `scheduled_transaction_id`, `account_id`, `occurrence_date`, `expected_amount` and `name`. The contract's `Notification` gets `MISSING_PAYMENT` and those fields
- [ ] Tests: the spec's Sweep list (one per overdue Occurrence, none for a suggested one or for history, a second run raises nothing, RLS)
- [ ] `docs/architecture/consistency.md`: a row for the sweep (there's no command, so it's triggered by time)
- [ ] `make generate`, `make lint` and `make test-integration` pass
- [ ] Tag the merge commit `v0.15.0` with upgrade notes: the contract is additive, and the worker now runs an hourly sweep
- [ ] Don't change the spec's shape: anything that seems wrong is a comment on the spec
