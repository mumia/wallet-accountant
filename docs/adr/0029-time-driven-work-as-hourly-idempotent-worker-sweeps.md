# Time-driven work runs as hourly worker sweeps, made idempotent by name-based stream IDs

Some effects aren't caused by a command or an event, but by time passing: an Occurrence of a Scheduled transaction becomes Overdue when its matching window ends, without anything being recorded. Such work runs as a **sweep** in the `worker` run mode (ADR-0009), and so in `all` too:

- **It runs when the worker starts, and then every hour.** A small generic runner in `internal/platform/periodic` drives every sweep. A run that fails is logged and its span marked failed, and the sweep runs again at the next tick. The sweeps stop with the worker.
- **It runs in each Household's scope.** The sweep lists the Households in instance scope, then runs each one in its own database transaction as `wa_app`, scoped to it under row-level security (ADR-0014), with no actor, since no User asked for it. A Household that fails is rolled back and reported, and the others are still swept. So the worker connects as `wa_app` for its sweeps, as well as `wa_event_store_reader` for forwarding events.
- **It is idempotent through name-based stream IDs.** What a sweep records goes into a stream whose ID is a name-based UUID (v5) of what it's about, as Budget streams are named after their Category. For example, a missing-payment Notification's ID comes from the Scheduled transaction's ID and the Occurrence's date. Sweeping again finds the stream already there and records nothing, so a sweep can be run at any time, as often as needed, by any number of workers. Racing workers meet on the stream's version, and the one that loses retries and records nothing.
- **"Today" is the UTC date** of the server's clock, as for cash Transactions and the end of a month (ADR-0024). There's no Household time zone yet. A sweep doesn't remember when it last ran: it works out what's true now from the folds, so a missed or late run catches up by itself.

The first sweep is `planning.missing-payments` (scheduled-transactions spec): one missing-payment Notification per Overdue Occurrence with no suggested Match.

The second is `households.unused-identities` (ADR-0031), which deletes identities at the OpenID Connect provider. It differs in two ways. It lists Invitations in instance scope and enters the scope of each, instead of visiting every Household. And it records into the Invitation's own stream, where the Decider refuses a second record, instead of a name-based one.

We rejected a **timer per Occurrence** (a scheduled job, or a "due at" row the worker polls for each one): every change of a schedule, Match, Skip or Unskip would have to create, move or cancel timers, and the timers could drift from what the folds say. A sweep reads the folds as they are. We rejected an **external cron** (a Kubernetes CronJob calling the binary or an endpoint): it's one more thing to deploy and secure for self-hosters, and it wouldn't run in `all` or in the tests' harness. We rejected **sweeping more often**: nothing it raises needs to be quicker than an hour, since Occurrences are dated by day. An hour costs one read per Household.

## Consequences

- A sweep must be idempotent and must work out its effects from the current folds, never from the time of its last run. Every effect it records needs a name-based stream ID, or another check that refuses it the second time.
- What a sweep raises shows up within an hour of becoming true, plus however long the worker was down.
- Because effects are worked out from the folds, a sweep's first run after a release acts on all the history that qualifies. A sweep that shouldn't act on old data must say what's too old. The missing-payment sweep skips Occurrences dated before the day their term was recorded.
- The tests' harness runs no sweep unless a test asks for one, and tests run a sweep themselves when they choose.
