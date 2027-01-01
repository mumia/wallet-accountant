# 02: Claim an Invitation through the provisioning port

**What to build:** the domain side of ADR-0031: the claim, the new redemption rule and the identity provisioning port, tested against an in-memory fake. Spec: `../spec.md`. ADR-0031, "Claiming an Invitation" and "Events and personal data".

**Blocked by:** 01, realms/05, realms/07

**Status:** resolved

- [x] **Port** `IdentityProvisioner` in the households hexagon, with:
  - `LoginNameExists(email)`;
  - `CreateUser(id, email, displayName)`, idempotent;
  - `HasAuthMethod(id)`;
  - `SendSetupEmail(id)`, which emails a new setup link each call and invalidates the previous one. It never returns the link.

  Plus an in-memory fake, and a disabled implementation for when nothing is configured.
- [x] **Invitation Decider:**
  - `invitation.claimed` carries the OIDC issuer and subject, and has no `actorid`;
  - `invitation.claimreleased`;
  - the fold gains the claimed issuer and subject, and an instance-scope lookup leads from them to the Invitation;
  - claiming is refused when the Invitation is redeemed, revoked, expired or already claimed;
  - a claim doesn't extend the expiry and doesn't block revocation.
- [x] **Redeem:** a claimed Invitation redeemed by any other subject gets the uniform invalid-code error. Bootstrap, recovery, Realm and Household codes all follow this rule
- [x] **Redeem without a code:** `createRedemption` and `createRegistration` with no `invitation_code` redeem the Invitation the caller's issuer and subject claimed. No claim, or a released, expired, revoked or redeemed one, gets the uniform invalid-code error
- [x] **`createInvitationLookup`:** resolves the code in instance scope, then sets the Invitation's scope, and returns its state:
  - `CLAIMED_ACTIVE` when `HasAuthMethod` is true;
  - `account_creation_available` comes from the configured provisioner.
- [x] **`createInvitationAccount`:**
  - pre-checks `LoginNameExists`, and answers `login-name-taken` with nothing claimed;
  - generates the user ID, and commits `invitation.claimed` in the Invitation's scope;
  - after the commit, `CreateUser` then `SendSetupEmail`, and answers 202;
  - a login-name conflict from `CreateUser` records `invitation.claimreleased` and answers `login-name-taken`;
  - any other failure answers `identity-provider-unavailable` and leaves the claim in place.
- [x] **Resume:** for a code claimed by a user with no auth method, `createInvitationAccount` sends a new setup email to the address given first, ignoring the request's email and display name. Only if the user was never created does it create them from the request. If the user has an auth method, it answers `invitation-claimed`
- [x] At most one setup email a minute per Invitation, counted in memory. A resume within the minute answers 202 and sends nothing
- [x] The email is never written to the event store or logged. The display name is only passed to the provisioner
- [x] Tests for the races:
  - two concurrent claims of one code: one wins, and the loser makes no `CreateUser` call;
  - a claim, then a redemption by another subject;
  - a claim, then a revocation;
  - a claim, then expiry;
  - a claimant redeeming with no code, and an identity with no claim trying the same.
- [x] `docs/architecture/consistency.md` updated: the claim is immediate, and the IdP calls follow its commit
- [x] The 501 stubs from 01 are deleted
- [x] `make lint` and `make test-integration` pass

## Comments

- **Done (agent, 2027-01-01).** The service is `internal/households/app/invitation_accounts.go` and the port `identity_provisioner.go` beside it. The disabled provisioner is in `adapters/idp`, the in-memory one in `adapters/idp/idptest`. Production always gets the disabled one until ticket 04, so nothing can be claimed there yet.
  - The port also has `Available()`, which `account_creation_available` reads. `CreateUser` must succeed when a user with that ID exists, **whatever its email**, and return `ErrLoginNameTaken` only when there's none. The resume relies on it: it calls `CreateUser` again, and a wrong conflict there would release the claim of someone who has an account. `HasAuthMethod` answers false for a user who doesn't exist.
  - **Reissuing a bootstrap or recovery Invitation ends its claim.** The ADR doesn't say so, but each Realm has only one of each, so a claim under a mistyped email would otherwise block it for good. Ticket 07 has a comment about what this means for the sweep.
  - The minute between emails is counted per claimed subject, and reserved before the claim is committed. So someone else calling while the identity is being created can't get it created with their email.
  - Two people claiming at once: the loser gets `invitation-claimed`, although the winner may have no credential yet. Repeating the request is then the resume.
  - A lookup of a claimed Invitation while the provider is down answers 503 `identity-provider-unavailable`, through the contract's default response. With provisioning off, a claimed Invitation reads as `CLAIMED_PENDING`.
