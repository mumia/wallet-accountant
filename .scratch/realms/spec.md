# Spec: Realms

Status: ready-for-agent

Today one instance has one set of Users, one Instance administrator, and Households that are the tenant (ADR-0005). This spec puts **Realms** above Households, so several families can share one self-hosted instance and each manage their Households completely independently. The decision, and the reasons for it, are in **ADR-0030**. The glossary is in `internal/households/CONTEXT.md`. Both were settled with the user on 2026-12-07, and the docs are already written.

This spec covers only the backend. The UI gets its own spec in `../wallet-accountant-ui` once ticket 01's contract lands.

## Problem Statement

A second family on the instance would share the instance's admission and its single Instance administrator with the first. Any Member of any Household can admit a stranger to the whole instance (ADR-0025). Nothing in the data model says which family a Household belongs to, so the database can't keep families apart, and "who can see whom" depends on every query being written correctly forever.

## Solution

- **Realms.** `bootstrap` creates a **Realm** and prints its ID and a bootstrap Invitation. Whoever redeems that code becomes the Realm's first **Operator** and names the Realm.
- **Admission.** A User is let into a Realm by an **Admission**, granted by redeeming any Invitation to that Realm or to one of its Households.
- **Operators** control admission:
  - promote and demote other Operators;
  - issue Realm invitations;
  - revoke an Admission, which also removes the User from every Household of theirs in that Realm.

  They never see Household data unless they are Members.
- **Isolation.** Every row and every event carries its Realm. Row-level security checks it in three nested scopes: instance, Realm and Household.
- **Paths.** Every Household path moves under `/realms/{realm_id}`.
- **Removals.** Instance administrator is removed entirely.

## User Stories

### Creating a Realm

1. As whoever runs the deployment, I want `bootstrap` to create a new Realm and print its ID and a bootstrap code, so that I can start a space for another family without anyone being able to claim it first.
2. As the person redeeming a bootstrap code, I want to name the Realm while registering, so that everyone admitted later knows which space they're in.
3. As someone who already uses another Realm, I want to redeem a bootstrap code with my existing identity, so that I can run a second Realm without a second login.
4. As whoever runs the deployment, I want `bootstrap --realm <id>` to reissue a code nobody has redeemed yet, so that a lost code doesn't strand a new Realm.
5. As whoever runs the deployment, I want `bootstrap --realm <id>` on a Realm with an Operator to issue a recovery code that makes its redeemer an Operator, so that a Realm whose only Operator lost their identity can be recovered.
6. As whoever runs the deployment, I want a read-only run mode that lists every Realm's ID, name and creation time, so that I can find the ID to recover.

### Using Realms

7. As a User, I want to list the Realms I'm admitted to, with their names and whether I'm an Operator, so that I can choose where to go.
8. As a User admitted to a Realm, I want to create Households in it, so that my family can keep its books.
9. As a User, I want a Realm I'm not admitted to, or a Household in another Realm, to look exactly like one that doesn't exist, so that Realms can't be discovered.
10. As a User removed from every Realm, I want to be treated as Unregistered and still be able to redeem a new code, so that I can be let back in.

### Operators

11. As an Operator, I want to rename my Realm, so that a name chosen in a hurry isn't permanent.
12. As an Operator, I want to list everyone admitted to my Realm, with their display names, when they were admitted and whether they're an Operator, so that I know who is in it.
13. As an Operator, I want to promote an admitted User to Operator, so that admission doesn't depend on one person.
14. As an Operator, I want to demote any other Operator, but never leave the Realm with none, so that the Realm can always be managed.
15. As an Operator, I want to issue, list and revoke Invitations to the Realm alone, so that a new family can join and start their own Household.
16. As an Operator, I want to revoke a User's Admission, which removes them from every Household of theirs in the Realm at once, so that they lose access straight away.
17. As an Operator, I want that revocation refused if it would leave a Household with no Members, or if the User is still an Operator, so that no Household is orphaned and no Operator is removed by surprise.
18. As an Operator, I want a Notification when an Operator is promoted (including by a recovery code), demoted, or an Admission is revoked, so that admission changes never happen silently.

### Members

19. As a Member, I want an Invitation to my Household to admit its redeemer to my Realm and my Household in one step, so that sharing books still takes one code (ADR-0025).
20. As a Member, I want the usual removal Notification when an Operator revokes another Member's Admission, so that I know they can no longer see our books.

## Implementation Decisions

### Contract

Every change below lands in ticket 01. Operations that don't exist yet answer 501 until their ticket lands. This is a breaking contract change: the UI moves every Household call under `/realms/{realm_id}`.

- **Moved paths.** Every `/households…` path becomes `/realms/{realm_id}/households…`, with no other change to its shape. `createHousehold` is `POST /realms/{realm_id}/households`.
- **Realms:**
  - `GET /realms` → `RealmList`, the Realms the caller is admitted to: `{ id, name, is_operator }`;
  - `GET /realms/{realm_id}` → `Realm`;
  - `PATCH /realms/{realm_id}` → `{ name }`, Operators only.
- **Admissions** (Operators only):
  - `GET /realms/{realm_id}/admissions` → `{ user_id, display_name, admitted_at, is_operator }`;
  - `DELETE /realms/{realm_id}/admissions/{user_id}` → 204.
- **Operators** (Operators only):
  - `PUT /realms/{realm_id}/operators/{user_id}` → 204, promote;
  - `DELETE /realms/{realm_id}/operators/{user_id}` → 204, demote.
- **Realm invitations** (Operators only): `POST`, `GET /realms/{realm_id}/invitations` and `DELETE /realms/{realm_id}/invitations/{invitation_id}`, shaped like the Household Invitation operations (code shown once, `issued_by`, `expires_at`).
- **Realm Notifications** (Operators only): `GET /realms/{realm_id}/notifications` and `POST /realms/{realm_id}/notifications/{notification_id}/read`. New kinds:
  - `OPERATOR_PROMOTED`: `member` and `promoted_by`; `promoted_by` is absent for a recovery code;
  - `OPERATOR_DEMOTED`: `member` and `demoted_by`;
  - `ADMISSION_REVOKED`: `member` and `revoked_by`.
- **Redeeming codes:**
  - `POST /registrations` (Unregistered) accepts any kind of code.
  - `POST /memberships` is replaced by `POST /redemptions` (an existing User), which also accepts any kind of code.
  - Both take an optional `realm_name`, required only for a bootstrap code. Without it the answer is 422 `/problems/realm-name-required` and the code stays unused.
  - Both answer with the Realm and, for a Household code, the Household.
- **`Me`:** loses `is_instance_administrator`.
- **New problem types:**
  - `/problems/realm-name-required` (422);
  - `/problems/last-operator` (409, demoting the last Operator);
  - `/problems/operator-admission` (409, revoking an Operator's Admission);
  - `/problems/last-member` (409, reused for a revocation that would empty a Household; `detail` names the Household);
  - `/problems/operator-required` (403, a non-Operator calling an Operator-only operation in a Realm they are admitted to).
- **Realm not visible:** a Realm the caller isn't admitted to answers 404 to every operation, Operator-only or not.

### Schema and isolation

- **Migrations.** One new migration does all of this. Existing migrations are not rewritten: the deployed databases already have them applied.
  1. Empties every table, event store included.
  2. Adds `realm_id NOT NULL` to every table except `users`, the identity lookup, the Invitation code lookup and the new `realms` registry.
  3. Adds the composite foreign keys `(realm_id, household_id)` → `households (realm_id, id)`.
  4. Rewrites every policy for the three nested scopes in ADR-0030.

  The data reset was agreed. The deploy notes must say so.
- **Instance-scope tables.** `users`, the identity lookup, the code lookup and `realms` stay visible only when neither setting is set. The code lookup gains a nullable `realm_id` as data (the Realm a code admits to), not as a policy column.
- **Settings.** `app.realm_id` is set wherever `app.household_id` is set today:
  - the event store's transaction scope;
  - the idempotency middleware;
  - forwarding;
  - `rebuild`;
  - the request middleware.

  Each is read with `NULLIF(current_setting('app.realm_id', true), '')::uuid`.
- **Events.** `realmid` is a new CloudEvents extension attribute. Events in instance scope carry neither `realmid` nor `householdid`. Events in Realm scope carry `realmid` only. Household events carry both.
- **Test helpers.** `databasetest` gets `AssertRealmIsolation`, and every existing Household isolation assertion also checks that another Realm can't read the row.

### Households domain

- **New aggregates:**
  - Realm: `realm.created`, `realm.named`, `realm.renamed`, `realm.operatorpromoted`, `realm.operatordemoted`;
  - Admission, one stream per Realm and User: `admission.granted`, `admission.revoked`.
- **Invitation.**
  - The Invitation gains a kind: `bootstrap`, `recovery`, `realm` or `household`.
  - The fixed, well-known bootstrap stream ID becomes one bootstrap Invitation stream and one recovery Invitation stream per Realm, each derived from the Realm ID, so each is reissued rather than duplicated.
- **User.**
  - The User loses the Instance administrator flag.
  - `user.registered` no longer carries a role.
- **Redemption order.** Redeeming a code runs in one transaction, in scope order:
  1. **Instance scope:** look up the code, and register the User if needed.
  2. **Realm scope:** grant the Admission if the User has none in this Realm. For a bootstrap code, name the Realm and promote the redeemer. For a recovery code, promote the redeemer and raise `OPERATOR_PROMOTED`. Then mark a Realm-scope Invitation redeemed.
  3. **Household scope**, for a Household code: add the Member, then mark the Invitation redeemed, as ADR-0025 describes.
- **Revoking an Admission** follows ADR-0030:
  1. Refuse if the User is an Operator.
  2. Refuse if they are the last Member of any Household in the Realm, checking all of them before changing anything.
  3. Record `admission.revoked`.
  4. Remove the Member from each Household in Household scope, with the usual `MEMBER_REMOVED` Notification, actor = the Operator.
  5. Raise `ADMISSION_REVOKED`.
- **Creating a Household** requires an Admission to the Realm in the path.

### Run modes and sweeps

- **`bootstrap` run mode:**
  - No arguments: creates a Realm and prints `realm: <id>` and the code with `fmt`.
  - `--realm <id>`: reissues the bootstrap code if it hasn't been redeemed. If the Realm already has an Operator, it issues or reissues the recovery code instead.
  - An unknown ID is an error.
- **New `realms` run mode** lists ID, name (or `(unnamed)`) and creation time.
- **Make targets.** `make local-bootstrap` and `make prod-bootstrap` take `REALM=<id>`, and `make local-realms` and `make prod-realms` run the listing. The `local-smoke` and browser tests follow.
- **Time-driven sweeps** (ADR-0029) list Realms in instance scope, then each Realm's Households in Realm scope.

## Testing Decisions

- Decider tests for Realm and Admission:
  - the last Operator can't be demoted;
  - promoting needs an Admission;
  - renaming refuses a blank name;
  - granting twice is refused;
  - revoking twice is refused.
- Row-level security tests:
  - every table is covered by `AssertRealmIsolation` or `AssertInstanceScopeOnly`;
  - the migration test lists which is which, so a new table can't skip both.
- HTTP tests:
  - another Realm's Realm, Household and every nested resource answer 404;
  - a non-Operator gets 403 on Operator-only operations;
  - a revocation that would empty a Household changes nothing.
- Run-mode tests: `bootstrap` and `realms` cover creating, reissuing, recovering and an unknown ID.
- `make lint` and `make test-integration` pass on every ticket.

## Out of Scope

- The UI: its own spec in `../wallet-accountant-ui`.
- Deleting or archiving a Realm, and erasure.
- Moving a Household between Realms.
- Per-Realm display names.
- Notifications for Admissions granted. Only promotions, demotions and revocations notify Operators.

## Further Notes

- ADR-0030, the amendments to ADR-0005, 0014, 0017 and 0025, and the glossary changes are already written. Each ticket updates `docs/architecture/consistency.md` for the commands it adds or changes.
- Deploying ticket 02 empties production. Tag the release and say so in the release notes.
