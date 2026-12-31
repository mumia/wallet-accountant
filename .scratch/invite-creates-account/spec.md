# Spec: Accepting an Invitation can create the identity

Status: ready-for-agent

Today an invited person needs a Zitadel account before they can redeem their Invitation. Self-registration is off (ADR-0022), so someone has to create it by hand in the Zitadel console, including for every new Realm's first Operator. This spec lets the invite page create the account. The decision and its reasons are in **ADR-0031**, and the glossary term **Claim** is in `internal/households/CONTEXT.md`. Both were settled with the user on 2026-12-08. On 2026-12-31 the user decided that the email must be verified, so Zitadel emails the setup link, and that unused Zitadel users are cleaned up.

It builds on the Realms work (`.scratch/realms/`): Realm-scoped Invitations, `createRedemption`, and bootstrap and recovery per Realm.

## Flow

1. The UI opens `/invite#<code>` and calls `createInvitationLookup`. The response says whether the code is open or claimed, and whether account creation is available.
2. **I have an account:** sign in, then `createRedemption` or `createRegistration` as today.
3. **Create an account:** the person types an email and a display name, and the UI calls `createInvitationAccount`.
   - The backend checks the email isn't already a login name in the users org.
   - It records `invitation.claimed` with an app-chosen Zitadel user ID.
   - It creates the Zitadel user with that ID, and has Zitadel email the person a link to set their password. The page says to check the email.
4. The person opens the link, which proves the email is theirs, and sets a password on Zitadel's v1 invite page. Zitadel then redirects to the users org's default redirect, the UI's `/invite/done`.
5. The UI signs them in through OIDC. At this first sign-in Zitadel makes them enroll TOTP or a security key, with no skip. Then the UI redeems the claimed Invitation, without the code, because the link may have been opened on another device. Only the claiming subject can redeem it.

An hourly sweep deletes Zitadel users who never set a password, and an alert reports those who set one but never joined (ticket 07).

## Out of scope

- Email notifications from the app.
- Correcting a mistyped email on a claimed Invitation. Issue a new Invitation instead.
- Any IdP other than Zitadel: without provisioning configured, the invite page falls back to sign-in only.
