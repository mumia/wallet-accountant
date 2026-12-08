# 05: Invitations to the Realm

**What to build:** Operators issue, list and revoke Invitations to the Realm alone. Redeeming one grants an Admission and no membership. Spec: user story 15. ADR-0030, "Invitations".

**Blocked by:** 03

**Status:** ready-for-agent

- [ ] **`createRealmInvitation`:**
  - Operators only;
  - kind `realm`, in Realm scope, a new stream each time;
  - expires after 24 hours;
  - the code is shown once.
- [ ] `listRealmInvitations`: open Invitations only, with `issued_by` and `expires_at`, and never the code
- [ ] `revokeRealmInvitation`: any Operator, including for one another Operator issued. A revoked code gets the same error as an unknown one
- [ ] **Redeeming a Realm code:**
  - `createRegistration` and `createRedemption` grant the Admission;
  - a User already admitted to that Realm gets 409, and the code stays unused.
- [ ] `docs/architecture/consistency.md` updated
- [ ] The 501 stubs for these operations are deleted
- [ ] `make lint` and `make test-integration` pass

## Comments
