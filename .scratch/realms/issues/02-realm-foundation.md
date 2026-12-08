# 02: One Realm end to end: schema, scopes, bootstrap and redemption

**What to build:** the tracer bullet.
- `bootstrap` creates a Realm.
- Redeeming its code makes the first Operator and names the Realm.
- Households live in a Realm.
- Every row and event carries its Realm, and row-level security checks it in three nested scopes.

Instance administrator disappears. Spec: `../spec.md`, "Schema and isolation", "Households domain" and "Run modes and sweeps". ADR-0030.

**Blocked by:** 01

**Status:** resolved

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

- **Done (agent).**
  - **Migration** `000038_realms.up.sql`: truncates every table (event store, Watermill offsets and processed events included); adds the instance-scope `realms` registry; `realm_id NOT NULL` on every Household and Realm table, defaulting to the transaction's `app.realm_id` so adapters needn't name it (the policies still check it); composite FKs `(realm_id, household_id)` → `households (realm_id, household_id)` (the key column is `household_id`); `event_store.realmid` with a three-scope policy; `invitation_codes.realm_id` and `idempotency_keys.realm_id` as data; `users.is_instance_administrator` dropped; `invitations.role` renamed `kind`. New Realm-scope tables: `realm_folds` (the Realm fold; `realms` is taken by the registry), `operators`, `admissions`. `invitations` and `user_households` became Realm-scope, as the README of the exploration notes said.
  - **Table classification**: `TestEveryTableIsClassifiedByItsScope` (migration test) lists every table as Household-isolated, Realm-isolated, instance-scope-only (`users`, `user_identities`, `invitation_codes`, `realms`, and `idempotency_keys`, reserved before the scope is known) or without RLS (`watermill_offsets_events`, `processed_events`, `schema_migrations`), and checks each one's forced RLS, `realm_id NOT NULL` and policy. `AssertHouseholdIsolation` now seeds its Households (the FK) and also checks the same Household ID under another Realm, Realm scope and moving a row to another Realm; `AssertRealmIsolation` is new.
  - **Request middleware**: `httpapi.realmScope` puts the path's Realm in the request context (`platform/tenancy`); `InHousehold` sets `app.realm_id`, checks the Admission, then sets the Household, so the ~60 `InHousehold` callers didn't change. `TestEveryOperationUnderAnotherRealmIsNotFound` (`internal/wiring`) walks every operation under `/realms/{realm_id}` from the Bruno collection: a caller not admitted to the Realm, an unknown Realm, and a member's own Household under another Realm all get 404 (the still-pending operations 501).
  - **Tests use real Realms.** `httpapi.PlaceholderRealmID` is gone. `apitest.Start` creates a real Realm (through the bootstrap service) with the fixed ID `apitest.RealmID`, so test paths can still name it; it is founded (bootstrap code redeemed, named `Realm`) by a separate founder identity before the first Invitation to it is seeded. `app.NewRealm`, `RegisterIn`, `SeedInvitationTo` and `BootstrapCode` give tests other Realms. `SeedInvitation` now issues a Realm-kind Invitation (`Users.IssueInvitation`, test seeding only, as before), which redeeming admits to the Realm only; ticket 05 makes Realm invitations real.
  - **Recovery codes**: the `recovery` kind exists, but redeeming one answers `invalid-invitation` until ticket 07 issues them. `bootstrap --realm` on a redeemed Realm fails with `ErrBootstrapRefused`.
  - **`realm_name` of only spaces** answers 422 `/problems/invalid-realm`, as the ticket 01 comment proposed.
  - **Unregistered** (no Admission in any Realm) is checked by listing the registry in instance scope and checking each Realm's Admission in its scope; no cross-Realm instance index. `createRegistration` accepts such a User and renames them; `apitest.RemoveFromEveryRealm` stands in for revocation (ticket 06) in its test.
  - **Local-cluster targets not run here**: `make local-bootstrap REALM=<id>` / `prod-bootstrap REALM=<id>` (`operator-pod.sh` reads `REALM`; the chart gains `operatorPod.realm`), `local-smoke` (redeems with a name, checks `realm-name-required`, reissue refused), `local-check` and the browser test (`browser-test.sh` bootstraps a Realm and passes `WA_BOOTSTRAP_CODE`; the stand-in UI gains a Redeem form). Their unit tests (`deploy/local`, chart tests) pass; the cluster runs need someone to run them.
- **Upgrade notes for the release's annotated tag** (no tag yet; conventions.md "Release notes"):

  > Realms: several families can now share one instance, each in its own Realm (ADR-0030).
  >
  > Upgrade notes
  > - **This release empties the database.** Migration 38 deletes every row of every table, the event store included; nothing from the single-tenant data is kept. Export anything you need before upgrading.
  > - The Instance administrator is gone. After upgrading, run `make prod-bootstrap` (the `bootstrap` run mode) to create a Realm: it prints `realm: <id>` and a bootstrap code. Keep the Realm's ID. Redeem the code with `realm_name` to become the Realm's first Operator. `make prod-bootstrap REALM=<id>` reissues an unredeemed code.
  > - Every Household path is now under `/realms/{realm_id}`, and `POST /memberships` is now `POST /redemptions`: update the UI before or with this release.
