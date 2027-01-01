# 06: Handoff to wallet-accountant-ui: the invite page with "create an account"

**What to build:** in `wallet-accountant-ui`, once ticket 01's tag exists: an invite page that offers both ways in. ADR-0031, "API". The UI repo writes its own spec from this.

**Blocked by:** 01

**Status:** ready-for-human

- [ ] Route `/invite#<code>`: the code is read from the fragment, never sent in a URL, and taken out of the address bar once read
- [ ] On load, `createInvitationLookup`:
  - **Open:** offer **I have an account** (sign in, then redeem) and, if `account_creation_available`, **Create an account**;
  - **Claimed, with no credential yet:** offer "sign in" and, if `account_creation_available`, "send the email again" (resume). With account creation off, every claimed Invitation reads as `CLAIMED_PENDING`, even if its account has a credential;
  - **Claimed, with a credential:** offer sign-in only;
  - **Invalid:** the existing uniform message;
  - **503 `identity-provider-unavailable`:** offer retry. Only a claimed code gets it, when the provider is down.
- [ ] Create an account:
  - collect the email and display name, call `createInvitationAccount`, and show "check your email" with the address typed and "send it again", and say the email comes from "Shire";
  - say that a mistyped address needs a new Invitation;
  - handle `login-name-taken` with "sign in instead", and `identity-provider-unavailable` with retry;
  - on `invitation-claimed`, run the lookup again and show its state. Of two people claiming at once, the loser gets it while the account may still have no credential.
- [ ] "Send the email again" after a reload asks for the email and display name, which the request requires and the page no longer has. The email goes to the address given first, so don't say it went to the one just typed
- [ ] A new route `/invite/done`, which is the users org's default redirect, starts the OIDC sign-in. It may open in another tab or on another device, so it must not depend on a stored code. Zitadel makes the person enroll TOTP or a security key there. After the callback, call `createRegistration` without `invitation_code`
- [ ] An Unregistered person who signs in without coming through `/invite/done` can also continue without a code. On `/problems/invalid-invitation`, ask for the code. That also covers a reissued bootstrap or recovery Invitation: reissuing ends the claim, and the account made from the old code redeems with the new one
- [ ] On 409 `/problems/already-registered` from `createRegistration` without a code, call `createRedemption` without one: a claimant who is already a User redeems their claim that way
- [ ] The register screen fills in the display name from userinfo's `name` (`profile` scope), because the ID token doesn't carry it
- [ ] For a bootstrap code, the Realm name field stays on the register screen. Without a code the UI can't tell, so it asks for the name on 422 `/problems/realm-name-required`

## Comments

- 2027-01-01, from ticket 02: added what the built behaviour means for the page: the lookup's 503, `invitation-claimed` for the loser of a race, `CLAIMED_PENDING` with account creation off, reissuing ending a claim, resuming after a reload, and a claimant who is already a User. The contract is unchanged, so `v0.19.0` stays the tag to pin.
- 2027-01-01, from the deploy repo: `/invite/done` is the users org's default redirect, so a password reset probably ends there too (not tried yet). It must work for someone who is already a User and has no claimed Invitation: sign them in and open the app as usual, without asking for a code.
