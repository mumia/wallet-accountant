# 06: Revoking an Admission

**What to build:** an Operator revokes a User's Admission. In the same transaction, that removes the User from every Household of theirs in the Realm. Spec: user stories 16, 17 and 20, and "Households domain". ADR-0030, "Inside a Realm".

**Blocked by:** 04

**Status:** ready-for-agent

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
