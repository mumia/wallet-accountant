# Spec: Accepting an Invitation can create the identity

Status: ready-for-agent

Today an invited person needs a Zitadel account before they can redeem their Invitation. Self-registration is off (ADR-0022), so someone has to create it by hand in the Zitadel console, including for every new Realm's first Operator. This spec lets the invite page create the account. The decision and its reasons are in **ADR-0031**, and the glossary term **Claim** is in `internal/households/CONTEXT.md`. Both were settled with the user on 2026-12-08.

It builds on the Realms work (`.scratch/realms/`): Realm-scoped Invitations, `createRedemption`, and bootstrap and recovery per Realm.

## Flow

1. The UI opens `/invite#<code>` and calls `createInvitationLookup`. The response says whether the code is open or claimed, and whether account creation is available.
2. **I have an account:** sign in, then `createRedemption` or `createRegistration` as today.
3. **Create an account:** the person types an email and a display name, and the UI calls `createInvitationAccount`.
   - The backend checks the email isn't already a login name in the users org.
   - It records `invitation.claimed` with an app-chosen Zitadel user ID.
   - It creates the Zitadel user with that ID, creates a Zitadel invite code, and returns the credential setup URL.
4. The person sets a password on Zitadel's v1 invite page. Zitadel then redirects to the users org's default redirect, the UI's `/invite/done`.
5. The UI signs them in through OIDC. At this first sign-in Zitadel makes them enroll TOTP or a security key, with no skip. Then the UI redeems the code. Only the claiming subject can redeem it.

## Out of scope

- Deleting orphan Zitadel users. It's a later sweep that would also need delete rights.
- Email verification and email notifications. ADR-0031, "Consequences".
- Any IdP other than Zitadel: without provisioning configured, the invite page falls back to sign-in only.
