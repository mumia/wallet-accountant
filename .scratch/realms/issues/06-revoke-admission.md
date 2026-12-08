# 06: Revoking an Admission

**What to build:** an Operator revokes a User's Admission. In the same transaction, that removes the User from every Household of theirs in the Realm. Spec: user stories 16, 17 and 20, and "Households domain". ADR-0030, "Inside a Realm".

**Blocked by:** 04

**Status:** resolved

- [ ] **`revokeAdmission`:**
  - Operators only;
  - a User with no Admission answers 404;
  - an Operator's Admission gets 409 `operator-admission`.
- [ ] **Order, in one database transaction:**
  1. Check every Household of the User in the Realm first. If they are the last Member of any, answer 409 `last-member` naming it, with nothing changed.
  2. Record `admission.revoked`.
  3. Switch to each Household's scope and remove the Member, with the usual `MEMBER_REMOVED` Notification and the Operator as actor.
  4. Raise `ADMISSION_REVOKED` in Realm scope.
- [ ] **Afterwards:**
  - the User no longer sees the Realm or its Households (404);
  - a User with no Admissions left is Unregistered;
  - a new code can admit them again.
- [ ] HTTP tests: a refused revocation changes nothing, a revocation touches only the Realm in the path, and the Admission can be granted again
- [ ] `docs/architecture/consistency.md` updated
- [ ] The 501 stub is deleted
- [ ] `make lint` and `make test-integration` pass

## Comments

- **Done (agent).**
  - **Domain.** `domain.RevokeAdmission{Operator}` / `AdmissionRevoked` (`admission.revoked`, `AdmissionRevokedType`) on the Admission Decider: no Admission (never granted, or already revoked) gets `ErrNotAdmitted`, an Operator `ErrOperatorAdmission`. A revoked Admission keeps its stream: `GrantAdmission` grants it again on the same one. The Notification Decider gains `RaiseAdmissionRevoked{MemberID, RevokedBy}`, kind `admission_revoked` (`domain.RevokedAdmission`; the name `AdmissionRevoked` is the event's), `revokedby` in the event. Decider tests in `domain/realm_test.go` and `domain/notification_test.go`.
  - **Migration `000041_admission_revocations.up.sql`** adds `admissions.revoked_at` (nullable). The row stays on revocation, so the stream's version survives and a new code continues it; `IsAdmitted`, `AdmittedTo` and `Admissions` leave revoked rows out, and `AdmissionFolds` maps `revoked_at` to `Granted`/`RevokedAt`.
  - **App.** `Realms.Revoke` (`app/admissions.go`) goes through `realmAccess.asOperator` and runs the ADR-0030 order in one transaction: refuse an Operator and a missing Admission (the Decider, before anything else), check every Household of the User (`HouseholdLookups.HouseholdsOf`) in its own scope and refuse with `*app.LastMemberError` (which `errors.Is` `ErrLastMember` and names the Household), record `admission.revoked`, `RemoveMember` in each Household's scope with the Operator as actor, then raise `ADMISSION_REVOKED` in Realm scope. The `MEMBER_REMOVED` Notifications are the usual deferred ones of the membership notifier, naming the Operator as `removed_by` because they are the events' actor. `NewRealms` now takes a `RealmAggregates` struct (Invitations, Notifications, Admissions, Households) and `HouseholdLookups`: **possible merge point with ticket 07**.
  - **Storage of the Notification.** `realm_notifications.revoked_by` (already there from ticket 04) is now written and read; `nameUsers` names `revoked_by` too.
  - **HTTP.** `RevokeAdmission` in `adapters/http/operators.go`: 404 for `realmNotVisible` and `ErrNotAdmitted`, 403 `operator-required`, 409 `/problems/operator-admission` (`OperatorAdmissionType`), 409 `/problems/last-member` with the Household's name and ID in `detail`. `pending.go`, its case in `realms_pending_integration_test.go` and `pendingOperations` (with its use in `internal/wiring/realm_isolation_integration_test.go`) are gone; every operation under another Realm must now answer 404.
  - **Tests** in `adapters/http/revoke_admission_integration_test.go`: a revocation removes the User from two Households, keeps the others, records `admission.revoked` and both `memberremoved` with the Operator as actor, raises `ADMISSION_REVOKED` (with `revoked_by`) and each Household's `MEMBER_REMOVED`; the User then gets 404 on the Realm and its Households and, with no Admission left, `registration-required`; revoking again is 404; a rebuild keeps it; a Realm code admits them again, in no Household. A last-member refusal changes nothing (event count, members, Households, Realm Notifications) and names the Household; an Operator's Admission (another's and one's own) is 409 until demoted; a User of another Realm and no User are 404; a non-Operator gets 403 with nothing recorded; a revocation in one Realm leaves the User's Admission and Households in another.
  - **Ticket 02's test** `TestAUserWithNoAdmissionIsUnregisteredAndCanRegisterAgain` now revokes through the API as the default Realm's founder (`apitest.App.Founder(realm)`, new); `apitest.RemoveFromEveryRealm` is gone.
  - `docs/architecture/consistency.md`: new row "Revoke Admission (`revokeAdmission`)".
