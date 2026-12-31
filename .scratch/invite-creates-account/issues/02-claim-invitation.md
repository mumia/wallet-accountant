# 02: Claim an Invitation through the provisioning port

**What to build:** the domain side of ADR-0031: the claim, the new redemption rule and the identity provisioning port, tested against an in-memory fake. Spec: `../spec.md`. ADR-0031, "Claiming an Invitation" and "Events and personal data".

**Blocked by:** 01, realms/05, realms/07

**Status:** ready-for-agent

- [ ] **Port** `IdentityProvisioner` in the households hexagon, with:
  - `LoginNameExists(email)`;
  - `CreateUser(id, email, displayName)`, idempotent;
  - `HasAuthMethod(id)`;
  - `SendSetupEmail(id)`, which emails a new setup link each call and invalidates the previous one. It never returns the link.

  Plus an in-memory fake, and a disabled implementation for when nothing is configured.
- [ ] **Invitation Decider:**
  - `invitation.claimed` carries the OIDC issuer and subject, and has no `actorid`;
  - `invitation.claimreleased`;
  - the fold gains the claimed issuer and subject, and an instance-scope lookup leads from them to the Invitation;
  - claiming is refused when the Invitation is redeemed, revoked, expired or already claimed;
  - a claim doesn't extend the expiry and doesn't block revocation.
- [ ] **Redeem:** a claimed Invitation redeemed by any other subject gets the uniform invalid-code error. Bootstrap, recovery, Realm and Household codes all follow this rule
- [ ] **Redeem without a code:** `createRedemption` and `createRegistration` with no `invitation_code` redeem the Invitation the caller's issuer and subject claimed. No claim, or a released, expired, revoked or redeemed one, gets the uniform invalid-code error
- [ ] **`createInvitationLookup`:** resolves the code in instance scope, then sets the Invitation's scope, and returns its state:
  - `CLAIMED_ACTIVE` when `HasAuthMethod` is true;
  - `account_creation_available` comes from the configured provisioner.
- [ ] **`createInvitationAccount`:**
  - pre-checks `LoginNameExists`, and answers `login-name-taken` with nothing claimed;
  - generates the user ID, and commits `invitation.claimed` in the Invitation's scope;
  - after the commit, `CreateUser` then `SendSetupEmail`, and answers 202;
  - a login-name conflict from `CreateUser` records `invitation.claimreleased` and answers `login-name-taken`;
  - any other failure answers `identity-provider-unavailable` and leaves the claim in place.
- [ ] **Resume:** for a code claimed by a user with no auth method, `createInvitationAccount` sends a new setup email to the address given first, ignoring the request's email and display name. Only if the user was never created does it create them from the request. If the user has an auth method, it answers `invitation-claimed`
- [ ] At most one setup email a minute per Invitation, counted in memory. A resume within the minute answers 202 and sends nothing
- [ ] The email is never written to the event store or logged. The display name is only passed to the provisioner
- [ ] Tests for the races:
  - two concurrent claims of one code: one wins, and the loser makes no `CreateUser` call;
  - a claim, then a redemption by another subject;
  - a claim, then a revocation;
  - a claim, then expiry;
  - a claimant redeeming with no code, and an identity with no claim trying the same.
- [ ] `docs/architecture/consistency.md` updated: the claim is immediate, and the IdP calls follow its commit
- [ ] The 501 stubs from 01 are deleted
- [ ] `make lint` and `make test-integration` pass

## Comments
