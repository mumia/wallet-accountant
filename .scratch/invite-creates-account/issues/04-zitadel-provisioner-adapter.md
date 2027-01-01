# 04: Zitadel identity provisioner and chart wiring

**What to build:** the Zitadel adapter for `IdentityProvisioner`, its configuration, and the chart values that turn it on. ADR-0031, "Zitadel: a users org with MFA required" and "Configuration".

**Blocked by:** 02, and the test mailbox in 05

**Status:** ready-for-agent

- [ ] **First, try the emailed link** on the local cluster with a test mailbox. Ticket 03 only tried `returnCode`, and the rest here comes from reading Zitadel v4.20.5's code. Check that:
  - `sendCode` with no `urlTemplate` emails a link to the v1 invite page, on the public issuer's address;
  - setting the password marks the email as verified and redirects to `/invite/done`;
  - `ORG_USER_MANAGER` can delete a user in the users org (for ticket 07).

  If any of these fails, stop and record it here before building
- [ ] The adapter follows ticket 03's Answer, except that the invite code is emailed:
  - `AddHumanUser` with our ID and `email.returnCode`, so there's no separate verification email;
  - `CreateInviteCode` with `sendCode` and `applicationName` "Wallet Accountant". Never `returnCode`: Zitadel would mark an unproven address as verified;
  - `GET …/authentication_methods` for `HasAuthMethod`;
  - the `loginNameQuery` search for `LoginNameExists`.

  On a retry, a 400 `COMMAND-7yiox1isql` for our own ID counts as success once `GET /v2/users/{id}` confirms the user is in the users org. A 409 `V3-DKcYh` is a taken login name
- [ ] Configuration, off unless the token and the org ID are both set:
  - `WA_IDP_PROVISIONING_TOKEN`;
  - `WA_IDP_USERS_ORG_ID`;
  - `WA_IDP_API_URL`, defaulting to the OIDC issuer. It must be the public address, because Zitadel builds the emailed link from the origin it's called at.

  When it's off, the disabled provisioner is used.
- [ ] Chart: an `identityProvisioning` block with `enabled`, `usersOrgId`, `tokenSecret {name, key}` and `apiUrl`. The README says Zitadel needs an active SMTP provider. Update the schema, README and helm tests
- [ ] Local: the deploy repo's setup Job creates the users org, its login policy, the provisioner machine user and its token's Secret, in the local cluster as in production (ticket 05), so `deploy/local` creates none of them. `make local-smoke` covers "create an account, open the link from the test mailbox, set a password, enroll TOTP, redeem without the code"
- [ ] The token never appears in logs or telemetry
- [ ] `make lint`, `make test-integration` and the helm tests pass

## Comments

- 2027-01-01, decided with the user: one Job in the deploy repo sets up the users org in both clusters, so there is one version of its policy. The merge order between the two repos doesn't matter; a failing smoke run in between is accepted.
- 2027-01-01, from ticket 02: the adapter implements `app.IdentityProvisioner`, whose comments are the contract. To get right:
  - On a 409 `V3-DKcYh`, check whether our own ID exists before returning `ErrLoginNameTaken`: two API processes can create the same user at once, and the loser may see the conflict on its own login name. `ErrLoginNameTaken` releases the claim.
  - Its errors are logged, so they must never hold the email or the display name, including text copied from Zitadel's responses.
  - Every call needs a timeout: the request waits for it.
  - `wiring.Options.IdentityProvisioner` replaces it in tests; `runAPI` falls back to `idp.Disabled`.
