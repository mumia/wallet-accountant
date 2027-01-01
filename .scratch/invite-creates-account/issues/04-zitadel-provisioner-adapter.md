# 04: Zitadel identity provisioner and chart wiring

**What to build:** the Zitadel adapter for `IdentityProvisioner`, its configuration, and the chart values that turn it on. ADR-0031, "Zitadel: a users org with MFA required" and "Configuration".

**Blocked by:** 02, and the test mailbox in 05

**Status:** ready-for-agent

- [x] **First, try the emailed link** on the local cluster with a test mailbox. Ticket 03 only tried `returnCode`, and the rest here comes from reading Zitadel v4.20.5's code. Check that:
  - `sendCode` with no `urlTemplate` emails a link to the v1 invite page, on the public issuer's address;
  - setting the password marks the email as verified and redirects to `/invite/done`;
  - `ORG_USER_MANAGER` can delete a user in the users org (for ticket 07).

  If any of these fails, stop and record it here before building
- [x] The adapter follows ticket 03's Answer, except that the invite code is emailed:
  - `AddHumanUser` with our ID and `email.returnCode`, so there's no separate verification email;
  - `CreateInviteCode` with `sendCode` and `applicationName` "Wallet Accountant". Never `returnCode`: Zitadel would mark an unproven address as verified;
  - `GET …/authentication_methods` for `HasAuthMethod`;
  - the `loginNameQuery` search for `LoginNameExists`.

  On a retry, a 400 `COMMAND-7yiox1isql` for our own ID counts as success once `GET /v2/users/{id}` confirms the user is in the users org. A 409 `V3-DKcYh` is a taken login name
- [x] Configuration, off unless the token and the org ID are both set:
  - `WA_IDP_PROVISIONING_TOKEN`;
  - `WA_IDP_USERS_ORG_ID`;
  - `WA_IDP_API_URL`, defaulting to the OIDC issuer. It must be the public address, because Zitadel builds the emailed link from the origin it's called at.

  When it's off, the disabled provisioner is used.
- [x] Chart: an `identityProvisioning` block with `enabled`, `usersOrgId`, `tokenSecret {name, key}` and `apiUrl`. The README says Zitadel needs an active SMTP provider. Update the schema, README and helm tests
- [ ] Local: the deploy repo's setup Job creates the users org, its login policy, the provisioner machine user and its token's Secret, in the local cluster as in production (ticket 05), so `deploy/local` creates none of them. `make local-smoke` covers "create an account, open the link from the test mailbox, set a password, enroll TOTP, redeem without the code"
- [x] The token never appears in logs or telemetry
- [ ] `make lint`, `make test-integration` and the helm tests pass

## Comments

- 2027-01-01, decided with the user: one Job in the deploy repo sets up the users org in both clusters, so there is one version of its policy. The merge order between the two repos doesn't matter; a failing smoke run in between is accepted.
- 2027-01-01, from ticket 02: the adapter implements `app.IdentityProvisioner`, whose comments are the contract. To get right:
  - On a 409 `V3-DKcYh`, check whether our own ID exists before returning `ErrLoginNameTaken`: two API processes can create the same user at once, and the loser may see the conflict on its own login name. `ErrLoginNameTaken` releases the claim.
  - Its errors are logged, so they must never hold the email or the display name, including text copied from Zitadel's responses.
  - Every call needs a timeout: the request waits for it.
  - `wiring.Options.IdentityProvisioner` replaces it in tests; `runAPI` falls back to `idp.Disabled`.
- 2027-01-01, **the emailed link works: go ahead and build.** Tried on a new local cluster from wallet-accountant-deploy's `main` at `294a356`, which has Mailpit and Zitadel's SMTP provider, so this ticket's wait for the test mailbox is over. Zitadel v4.20.5. Setup as in ticket 05: an org with the fixed ID `wallet-accountant-users`, the login policy from that repo's `docs/invite-account-creation-handoff.md`, and a machine user with only `ORG_USER_MANAGER` there. That user's PAT made every call below, and the cluster was deleted afterwards.
  - **The link:** `invite_code` with `{"sendCode":{"applicationName":"Wallet Accountant"}}` and no `urlTemplate` sent one email, "Invitation to Wallet Accountant", from "Shire". Its link is `https://auth.localhost:18443/ui/login/user/invite?authRequestID=&code=…&loginname=…&orgID=…&userID=…`. `AddHumanUser` with `email.returnCode` sent no email of its own.
  - **The password:** setting it on that page answered 302 to `https://wallet.localhost:18443/invite/done`. The email went from unverified to `isVerified: true`, and the authentication methods from none to `PASSWORD`. Only the redirect was checked: nothing serves that page yet.
  - **Deleting:** `DELETE /v2/users/{id}` answered 200 for a user without a password and for one with. The email and the ID can both be used again afterwards.
  - **Sending again:** the second email's link works, and the first then says "Code is invalid". Once there is a password, `invite_code` answers 400 `COMMAND-EF34g`.
  - **A user who doesn't exist:** `GET /v2/users/{id}` and `…/authentication_methods` both answer 404 `QUERY-Dfbg2`, which `HasAuthMethod` must turn into false. Deleting answers 404 `COMMAND-bd4ir1mblj`, which ticket 07's `DeleteUser` must count as success.
  - **The search misses names taken in other orgs.** User names are unique across the instance, but this token can't see the platform org's users, so `LoginNameExists` answers false for them. `AddHumanUser` then answers 409 `V3-DKcYh`, so these people reach `login-name-taken` by way of a claim and its release, not the pre-check.
  - **The token's reach:** in the platform org it could not read, create or delete a user (404 `AUTHZ-cdgFk`).
  - **For the smoke test:** setting the password sends a second email, "Password of user has changed", so pick the message by subject, not the newest one. The invite page can be driven with curl: a GET for the CSRF token and cookie, then a form POST.
  - **Not tried here:** enrolling the second factor at the first sign-in. Ticket 03 did that, with forced MFA.
- 2027-01-01, **the adapter, its configuration and the chart values are built.** Left: the Local item, which needs the users org, the provisioner's token and the chart values in the env repo's `clusters/local` (ticket 05).
  - The adapter is `internal/households/adapters/idp/zitadel.go`. Each call to Zitadel has 5 seconds.
  - **Zitadel's errors are matched by their ID, never by status alone.** It also answers 404 when the token has no rights (`AUTHZ-cdgFk`), and so does the Gateway while Zitadel is down. Taking those for "no such user" would release the claim of someone who has an account. An unknown error is a provider failure, and the claim stands. An upgrade of Zitadel that changes one of the three IDs would show up as 503s.
  - Zitadel requires a family name, so the display name is split at its first space, and a one-word name is used for both.
  - With only one of the token and the org ID set, provisioning is off and the app logs a warning. The token is a `config.Secret`, which prints as `[redacted]`.
  - Only the Deployment that serves the API gets the token: not `worker`, `migrate` or the operator pods.
  - Tried against the local Zitadel, with the app run on the Mac: the lookup's three states, one email, a resume within the minute, a taken email, a login name of the platform org (claimed, then released), the password through the emailed link, a wrong token (503), and 15 times 6 concurrent creations of one user. The app's logs held no token, email, name, code or user ID. **Not tried:** signing in with a second factor and redeeming without the code, which the smoke test is to cover.
