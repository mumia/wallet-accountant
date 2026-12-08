# 01: Contract: Realms in `api/openapi.yaml`

**What to build:** write the contract the spec settled, so the UI can pin its `openapi.yaml` to the merge commit. Spec: `../spec.md`, "Contract".

**Blocked by:** —

**Status:** resolved

- [ ] Every `/households…` path moves under `/realms/{realm_id}`, with a `RealmID` path parameter and no other change to its shape
- [ ] New operations:
  - `listRealms`, `getRealm`, `changeRealm`;
  - `listAdmissions`, `revokeAdmission`;
  - `promoteOperator`, `demoteOperator`;
  - `createRealmInvitation`, `listRealmInvitations`, `revokeRealmInvitation`;
  - `listRealmNotifications`, `markRealmNotificationRead`.
- [ ] `createMembership` (`POST /memberships`) is replaced by `createRedemption` (`POST /redemptions`). It and `createRegistration` accept an optional `realm_name` and answer with the Realm and, if there is one, the Household
- [ ] `Me` loses `is_instance_administrator`
- [ ] `Notification.kind` gains `OPERATOR_PROMOTED`, `OPERATOR_DEMOTED` and `ADMISSION_REVOKED`, with optional `promoted_by`, `demoted_by` and `revoked_by` (`UserRef`)
- [ ] New problem types: `realm-name-required` (422), `last-operator` (409), `operator-admission` (409), `operator-required` (403). `revokeAdmission` reuses `last-member` (409)
- [ ] Every operation under `/realms/{realm_id}` documents 404 for a Realm the caller isn't admitted to
- [ ] `make generate`, with the generated ogen code and Bruno collection committed
- [ ] Moved operations keep working. Their handlers take `realm_id` and ignore it until ticket 02, and the tests use a fixed placeholder Realm ID
- [ ] Every new operation answers 501 `/problems/not-implemented` through a `pending.go` stub that names its ticket. `createRedemption` keeps `createMembership`'s behaviour for Household codes
- [ ] `make lint` and `make test-integration` pass
- [ ] After merge: annotated tag on the merge commit, then tell the UI repo
- [ ] Do not change the contract's shape: anything that seems wrong goes as a comment on the spec

## Comments

- **Done (agent).** Contract in `api/openapi.yaml`, regenerated ogen code and Bruno collection.
  - Every Household path is under `/realms/{realm_id}` with `RealmID` as its first parameter. `createHousehold`, `listHouseholds` and `matchTransferLegs` had no 404 and now document one. `TestEveryRealmOperationNamesTheRealmAndDocuments404` (`internal/platform/httpapi/contract_test.go`) keeps every operation under a Realm that way, and keeps any path from starting with `/households`.
  - Until ticket 02, handlers ignore `realm_id`. Tests put `apitest.RealmID` (= `httpapi.PlaceholderRealmID`) in paths through `apitest.RealmPath`. Ticket 02 replaces both with real Realms. `createRegistration` and `createRedemption` answer with that placeholder Realm, named `Realm`, with `is_operator: false`.
  - `realm_name` on either redemption answers 501 until ticket 02, as new fields did in earlier contracts. `createRedemption` (`adapters/http/redemptions.go`) is `createMembership` renamed. `Users.Register` now also returns the Household joined.
  - Stubs are in `internal/households/adapters/http/pending.go`, one per operation, each naming its ticket: 03 realms, 04 operators, admissions list and Realm Notifications, 05 Realm invitations, 06 `revokeAdmission`. `realms_pending_integration_test.go` has one case per stub, and each ticket deletes its own case.
  - The idempotency middleware's Household-path regex now matches `/realms/{id}/households/{id}`. The `matchTransferLegs` `Location` is `/realms/{realm_id}/households/…`.
  - `vacuum-ignore.yaml` waives `should-limit-number-of-sub-resource-levels` for the 7 deepest Household paths, which the Realm prefix pushes to a fourth level.
  - `deploy/local/smoke.sh` and `check.sh` no longer check `is_instance_administrator`. `docs/architecture/conventions.md`, `consistency.md` and the Bruno README are updated.
- **Spec concerns (contract written as the spec says; raise with the spec owner):**
  1. The spec gives the Realm's ID as `id` (`{ id, name, is_operator }`). Every other schema names its ID after the resource (`household_id`, `invitation_id`, `user_id`), so `realm_id` would match them. The contract has `id` for now.
  2. Renaming a Realm to a blank name is refused with 422 (ticket 03), but the spec names no problem type for it. The contract documents `/problems/invalid-realm`, like `invalid-household` and `invalid-user`. A blank `realm_name` on a redemption will need the same type.
  3. A User removed from every Realm is Unregistered (story 10), but they are still a User. The contract says `createRegistration` accepts any Unregistered caller, gives the existing User the display name sent, and answers 409 `already-registered` only to a caller admitted to a Realm. `createRedemption` answers 403 `registration-required` to an Unregistered caller. Ticket 02 or 07 should confirm this.
  4. The answer to `createRegistration` is now `{ realm, household? }`, so it no longer carries the User's `user_id` and `display_name`. The UI reads those with `getMe` after registering.
  5. Details the spec leaves open, now in the contract: `promoteOperator` on someone who is already an Operator answers 204 and records nothing; `demoteOperator` on someone who isn't an Operator answers 404; an Operator may demote themselves unless they are the last one.

- Orchestrator: merged into the `realms` PR branch at 6cdb2ec. The annotated tag waits until PR #95 merges into `main`, because the release workflow only accepts tags on `main`. The release that tag cuts also carries ticket 02's database reset, so its upgrade notes must say the database is emptied.
