# 02: One Realm end to end: schema, scopes, bootstrap and redemption

**What to build:** the tracer bullet.
- `bootstrap` creates a Realm.
- Redeeming its code makes the first Operator and names the Realm.
- Households live in a Realm.
- Every row and event carries its Realm, and row-level security checks it in three nested scopes.

Instance administrator disappears. Spec: `../spec.md`, "Schema and isolation", "Households domain" and "Run modes and sweeps". ADR-0030.

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] **Migration.** One new migration (existing ones untouched):
  - empties every table, event store included;
  - adds the `realms` registry;
  - adds `realm_id NOT NULL` to every table except the four instance-scope ones;
  - adds the composite foreign keys `(realm_id, household_id)` → `households (realm_id, id)`;
  - rewrites every policy for the instance, Realm and Household scopes;
  - gives the code lookup a nullable `realm_id` as data.
- [ ] **`app.realm_id`** is set beside `app.household_id` in:
  - the event store's `Scope` and `setHousehold`;
  - idempotency;
  - forwarding;
  - `rebuild`;
  - `databasetest.InScope`.
- [ ] **`realmid`** CloudEvents attribute, written and read by the codec, forwarding and `rebuild`
- [ ] **Aggregates.** Realm Decider (`realm.created`, `realm.named`, `realm.operatorpromoted`) and Admission Decider (`admission.granted`), with stored folds and tests
- [ ] **Invitation kinds:**
  - the Invitation gains a kind;
  - the bootstrap Invitation is one stream per Realm, derived from the Realm ID;
  - the User loses the Instance administrator flag, and `user.registered` no longer carries a role.
- [ ] **`bootstrap` run mode:**
  - no arguments: creates a Realm and prints `realm: <id>` and the code;
  - `--realm <id>`: reissues the code while it is unredeemed, and is refused once it is redeemed (ticket 07 turns that refusal into recovery);
  - unknown ID: an error.
- [ ] **Redemption.** `createRegistration` and `createRedemption` redeem bootstrap and Household codes in scope order (instance, Realm, Household):
  - a bootstrap code requires `realm_name`, or answers 422 `realm-name-required` and leaves the code unused;
  - a Household code grants the Admission if the User has none in that Realm.
- [ ] **Request middleware.** It sets `app.realm_id` from the path for every `/realms/{realm_id}/…` operation. A Household in another Realm answers 404. `createHousehold` requires an Admission
- [ ] **Unregistered** now means "no Admission in any Realm"
- [ ] **Sweeps.** Time-driven sweeps list Realms in instance scope, then Households in Realm scope
- [ ] **Isolation tests.** `databasetest.AssertRealmIsolation`. The migration test classifies every table as Realm-isolated or instance-scope-only, and every existing Household isolation assertion also checks another Realm
- [ ] **Make targets.** `make local-bootstrap` and `make prod-bootstrap` take `REALM=<id>`. `local-smoke` and the browser test create a Realm and redeem with a name
- [ ] `docs/architecture/consistency.md` updated for registration, redemption, Create Household and the sweeps
- [ ] Release notes say this release empties the database
- [ ] `make lint` and `make test-integration` pass

## Comments
