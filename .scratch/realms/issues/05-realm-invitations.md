# 05: Invitations to the Realm

**What to build:** Operators issue, list and revoke Invitations to the Realm alone. Redeeming one grants an Admission and no membership. Spec: user story 15. ADR-0030, "Invitations".

**Blocked by:** 03

**Status:** resolved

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

- **Done (agent).**
  - **Domain.** `domain.IssueRealmInvitation{CodeHash, At}`: kind `realm`, a new stream each time (`ErrInvitationAlreadyIssued` on a second issue), expiring `CodeLifetime` after `At`. The fold keeps `IssuedBy`/`IssuedAt` from the envelope for a Realm or Household Invitation a User issued, never for one with `issuedby: operator`. Decider tests in `domain/invitation_test.go`.
  - **Migration `000039_realm_invitations.up.sql`** adds `issued_by`, `issued_at` and `revoked_at` (nullable) to `invitations`, plus a partial index for the open list. **Numbering:** ticket 04 runs in parallel and may also add a `000039_*`. Whichever merges second must renumber its migration, because golang-migrate refuses two files with the same version.
  - **App.** `Invitations.IssueToRealm`, `ListOpenToRealm` and `RevokeToRealm` go through `realmAccess.asOperator` (`Households.access()`). Revoking shares `Invitations.revoke` with Household Invitations. `InvitationReader.OpenInvitations`/`IsOpen` choose by the transaction's scope, as `InvitationFolds` does: a Household's when it is set to one, otherwise the Realm's (kind `realm` with `issued_by` set). So bootstrap/recovery codes and the test-only `Users.IssueInvitation` seeds are never listed.
  - **Redeeming.** `Users.redeem` gets `app.ErrAlreadyAdmitted` when a Realm code is redeemed by a User already admitted to that Realm. The rollback leaves the code unused. `createRedemption` answers 409 **`/problems/already-admitted`**, a new problem type: the spec says only "409". It is documented in the contract's `createRedemption` description, and the generated code and the Bruno collection were regenerated. `createRegistration` can't reach it, because a caller admitted anywhere already gets `already-registered`.
  - **HTTP** in `adapters/http/invitations.go`: `realmNotVisible` → 404, then `ErrOperatorRequired` → 403. A Household Invitation's ID on `revokeRealmInvitation` gets 404. Tests are in `adapters/http/realm_invitations_integration_test.go`: issue/list (no code, `issued_by`, `expires_at`, kind `realm`), 403 for a non-Operator on all three, admission without membership through both redemptions, 409 with the code still usable afterwards, revocation by another Operator, revoked code = unknown code, 404 for unknown/revoked/redeemed/expired/Household Invitations, expiry, replay, and rebuild.
  - **Second Operator stand-in.** Until `promoteOperator` (ticket 04) exists, `apitest.MakeOperator` (`internal/apitest/operators.go`) adds an `operators` row as wa_owner. Ticket 04 can replace its one use in `TestAnyOperatorRevokesARealmInvitation` with the API. (Done when ticket 04 merged: the test promotes Bea through `promoteOperator` and `MakeOperator` is gone.)
  - The ticket-05 stubs are gone from `pending.go`, along with their cases in `realms_pending_integration_test.go` and their `pendingOperations` entries. `consistency.md` has new rows for issuing and revoking a Realm Invitation, and `already-admitted` was added to Redeem Invitation.
