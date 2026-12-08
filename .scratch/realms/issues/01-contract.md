# 01: Contract: Realms in `api/openapi.yaml`

**What to build:** write the contract the spec settled, so the UI can pin its `openapi.yaml` to the merge commit. Spec: `../spec.md`, "Contract".

**Blocked by:** —

**Status:** ready-for-agent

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
