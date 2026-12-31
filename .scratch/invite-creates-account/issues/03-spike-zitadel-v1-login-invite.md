# 03: Spike: the credential setup flow in Zitadel's v1 login

**What to build:** nothing to keep. Answer how the browser gets from `createInvitationAccount` to a signed-in session on the platform Zitadel, which runs the **bundled v1 login** (`wallet-accountant-deploy/platform/zitadel/release.yaml`: `LoginV2.Required: false`). ADR-0031, "Configuration".

**Blocked by:** —

**Status:** resolved

Answer, against the local k3d Zitadel:

- [x] Does `zitadel.user.v2.UserService/CreateInviteCode` with `returnCode` work with the v1 login? What URL lets the user use that code to set a credential (password, passkey)? Is there a working `urlTemplate`, or must we fall back to `CreatePasswordResetCode` or the v1 "initialise user" flow?
- [x] With `forceMfa` on the users org, is the second factor enrolled in that same step, or at the first sign-in?
- [x] After the credential is set, where does the browser end up? Can it be sent back to the UI, or should the UI start the OIDC sign-in itself once the person returns? Write down the exact `credentialSetupUrlTemplate` value.
- [x] Which API reports "has an auth method" for `HasAuthMethod`: `ListAuthenticationMethodTypes`, or the user's state (`INITIAL` versus `ACTIVE`)?
- [x] Does `AddHumanUser` accept our UUIDv7 as `userId`, and is it then the token's `sub`?
- [x] Which status code and error does `AddHumanUser` return for a taken login name?
- [x] Is `ORG_USER_MANAGER` on the users org enough for every call above?

Record the answers under `## Answer`, and update ADR-0031's Configuration section if the answers change it.

## Answer

Run on 2026-12-08 against the local k3d cluster, Zitadel v4.20.5 with the v1 login. A throwaway org `spike-wa-users` had a forced-MFA login policy and a machine user that was **only `ORG_USER_MANAGER`** of that org. Every API call below used that machine user's PAT. The org was deleted afterwards.

**The working flow, end to end:**

1. `POST /v2/users/human` with `userId` set to our UUIDv7, `organization.orgId`, `username` set to the email, `profile`, and `email: {email, returnCode: {}}`. With `returnCode`, Zitadel sends no verification email and returns the code instead.
2. `POST /v2/users/{id}/invite_code` with `{"returnCode": {}}` returns `inviteCode`, for example `TXK1TZ`.
3. The browser goes to the v1 page:
   `{issuer}/ui/login/user/invite?userID={id}&loginname={email}&code={inviteCode}&orgID={usersOrgId}`
   The person sets a password there, typed twice.
4. On submit, Zitadel answers 302 to the **users org's login policy `defaultRedirectUri`**. We set it to `https://wallet.localhost:18443/invite/done`, so the person comes back to the UI.
5. The UI starts a normal PKCE sign-in with the `web` client. After the password, Zitadel shows **"2-Factor Setup", with no skip**: TOTP or U2F security key. After enrollment it completes the authorization code flow.
6. Tokens: `sub` equals our chosen UUIDv7, in both the ID token and the access token. The ID token has `amr: ["pwd","otp","mfa"]`. The access token has no `amr`.

**Answers to the questions:**

- **CreateInviteCode with v1:** it works with `returnCode` and the URL above. No `urlTemplate` is needed. `credentialSetupUrlTemplate` is `{issuer}/ui/login/user/invite?userID={userId}&loginname={loginName}&code={code}&orgID={orgId}`. Without an `authRequestID`, the page doesn't continue an OIDC flow. Instead it redirects to the org's `defaultRedirectUri`, which takes the person back to the UI.
- **The v1 invite page sets a password only.** A passkey can't be someone's *first* credential through this page. They can add one later, as a second factor at the MFA prompt or from their account. So "a passkey alone", which ADR-0031 lists, isn't available at sign-up with the v1 login.
- **MFA** is enrolled at the **first sign-in**, right after the password, and can't be skipped with `forceMfa` and `mfaInitSkipLifetime: 0s`. The invite page itself does no MFA.
- **HasAuthMethod:** use `GET /v2/users/{id}/authentication_methods`. It returns no `authMethodTypes` before a credential exists, `[PASSWORD]` after the invite, and `[TOTP, PASSWORD]` after enrollment. **The user state is no help**: `AddHumanUser` without a password gives `USER_STATE_ACTIVE`, not `INITIAL`.
- **Resume:**
  - A second `invite_code` call **invalidates the first code**: the old link answers "Code is invalid".
  - Once a password is set, Zitadel refuses a new invite code with 400 `COMMAND-EF34g` "User is already initialized". That backs up our own `HasAuthMethod` check.
- **Caller-chosen ID:** accepted, and it becomes `sub`.
- **Errors from AddHumanUser:**
  - same `userId` again (our idempotent retry): **400** `FAILED_PRECONDITION`, `COMMAND-7yiox1isql`, `Errors.User.AlreadyExisting`. Treat it as success, after confirming with `GET /v2/users/{id}` that the login name matches;
  - a taken username under a new ID: **409** `ALREADY_EXISTS`, `V3-DKcYh`. This is `login-name-taken`.
- **Pre-check:** `POST /v2/users` with `{"queries":[{"loginNameQuery":{"loginName":"…"}}]}` lists the matching user, and returns nothing for an unknown name.
- **Permissions:** `ORG_USER_MANAGER` on the users org was enough for every call: add a user, invite code, auth methods, search and get.

**Other findings that affect tickets 04–06:**

- **No project grant is needed for sign-in.** The Wallet Accountant project has no project check (`zitadel-setup.sh` sets no `projectAccessRequired` or `authorizationRequired`), so users of the new org signed in to the `web` app with no grant. Granting the project to the users org is optional. It only matters if we later turn the project check on.
- **The invite code is short**: 6 characters, uppercase and digits, from the instance's secret generator, valid 72 hours. It's only usable together with the user ID, which is a random UUIDv7 that only the claimant sees. Don't put the user ID anywhere public. The 72 hours outlive our 24-hour Invitation, which is harmless: someone who sets a credential after the Invitation expired gets an identity with no Admission.
- **The display name isn't in the ID token**: the app's OIDC apps don't assert userinfo in the ID token. The UI gets `name` from the userinfo endpoint (`profile` scope), or the setup Job turns on `idTokenUserinfoAssertion` for `web`.
- **`defaultRedirectUri` belongs to the users org's login policy**, so the deploy repo sets it per environment, pointing at the UI's `/invite/done` route.

## Comments

2026-12-31: the invite code is now emailed (`sendCode`) instead of returned, so the parts of the Answer about `returnCode` for the invite code and `credentialSetupUrlTemplate` no longer apply. Using an invite code marks the email as verified even when it was returned to the caller (`VerifyInviteCodeSetPassword` in Zitadel v4.20.5). Ticket 04 starts by trying the emailed link.
