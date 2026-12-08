# 02: Claim an Invitation through the provisioning port

**What to build:** the domain side of ADR-0031: the claim, the new redemption rule and the identity provisioning port, tested against an in-memory fake. Spec: `../spec.md`. ADR-0031, "Claiming an Invitation" and "Events and personal data".

**Blocked by:** 01, realms/05, realms/07

**Status:** ready-for-agent

- [ ] **Port** `IdentityProvisioner` in the households hexagon, with:
  - `LoginNameExists(email)`;
  - `CreateUser(id, email, displayName)`, idempotent;
  - `HasAuthMethod(id)`;
  - `CredentialSetupURL(id)`, which creates a new IdP invite code each call.

  Plus an in-memory fake, and a disabled implementation for when nothing is configured.
- [ ] **Invitation Decider:**
  - `invitation.claimed` carries the OIDC issuer and subject, and has no `actorid`;
  - `invitation.claimreleased`;
  - the fold gains the claimed issuer and subject;
  - claiming is refused when the Invitation is redeemed, revoked, expired or already claimed;
  - a claim doesn't extend the expiry and doesn't block revocation.
- [ ] **Redeem:** a claimed Invitation redeemed by any other subject gets the uniform invalid-code error. Bootstrap, recovery, Realm and Household codes all follow this rule
- [ ] **`createInvitationLookup`:** resolves the code in instance scope, then sets the Invitation's scope, and returns its state:
  - `CLAIMED_ACTIVE` when `HasAuthMethod` is true;
  - `account_creation_available` comes from the configured provisioner.
- [ ] **`createInvitationAccount`:**
  - pre-checks `LoginNameExists`, and answers `login-name-taken` with nothing claimed;
  - generates the user ID, and commits `invitation.claimed` in the Invitation's scope;
  - after the commit, `CreateUser` then `CredentialSetupURL`;
  - a login-name conflict from `CreateUser` records `invitation.claimreleased` and answers `login-name-taken`;
  - any other failure answers `identity-provider-unavailable` and leaves the claim in place.
- [ ] **Resume:** for a code claimed by a user with no auth method, `createInvitationAccount` answers with a new setup URL. If the user has an auth method, it answers `invitation-claimed`
- [ ] The email is never written to the event store or logged. The display name is only passed to the provisioner
- [ ] Tests for the races:
  - two concurrent claims of one code: one wins, and the loser makes no `CreateUser` call;
  - a claim, then a redemption by another subject;
  - a claim, then a revocation;
  - a claim, then expiry.
- [ ] `docs/architecture/consistency.md` updated: the claim is immediate, and the IdP calls follow its commit
- [ ] The 501 stubs from 01 are deleted
- [ ] `make lint` and `make test-integration` pass

## Comments
