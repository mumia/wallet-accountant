# 06: Handoff to wallet-accountant-ui: the invite page with "create an account"

**What to build:** in `wallet-accountant-ui`, once ticket 01's tag exists: an invite page that offers both ways in. ADR-0031, "API". The UI repo writes its own spec from this.

**Blocked by:** 01

**Status:** ready-for-human

- [ ] Route `/invite#<code>`: the code is read from the fragment, never sent in a URL, and taken out of the address bar once read
- [ ] On load, `createInvitationLookup`:
  - **Open:** offer **I have an account** (sign in, then redeem) and, if `account_creation_available`, **Create an account**;
  - **Claimed, with no credential yet:** offer "continue setting up your account" (resume) and "sign in";
  - **Claimed, with a credential:** offer sign-in only;
  - **Invalid:** the existing uniform message.
- [ ] Create an account:
  - collect the email and display name, call `createInvitationAccount`, and send the browser to `credential_setup_url`;
  - handle `login-name-taken` with "sign in instead", and `identity-provider-unavailable` with retry.
- [ ] Keep the code in `sessionStorage` before sending the browser to Zitadel. A new route `/invite/done`, which is the users org's default redirect, starts the OIDC sign-in. Zitadel makes the person enroll TOTP or a security key there. After the callback, redeem the stored code
- [ ] The register screen fills in the display name from userinfo's `name` (`profile` scope), because the ID token doesn't carry it
- [ ] For a bootstrap code, the Realm name field stays on the register screen

## Comments
