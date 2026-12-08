# Accepting an Invitation can create the identity

Until now, someone invited had to get an account in Zitadel first, made by hand because self-registration is off (ADR-0022), and only then sign in and redeem their Invitation (ADR-0017). Now the invite page also offers **Create an account**. The backend creates the identity in the IdP, Zitadel lets the person set their own credential, and they then sign in and redeem the Invitation as before. The person sees one flow instead of two steps owned by two different people.

This amends ADR-0010, ADR-0017, ADR-0022 and ADR-0025, and is built into ADR-0030.

## Account creation is an optional adapter

Account creation sits behind an **identity provisioning port** with a Zitadel adapter. The backend still never sees a password, a passkey or a TOTP secret (ADR-0010): it creates a user with no credential and sends the browser to the IdP's own page to set one. When provisioning is not configured, as with any other OIDC provider, the invite page offers only "sign in, then redeem", which is today's flow. ADR-0010's promise that any OIDC provider works still holds. The adapter is an extra, and the app never depends on it to decide admission: only redeeming an Invitation admits anyone (ADR-0017).

It works for every kind of Invitation: bootstrap, recovery, to the Realm and to a Household (ADR-0030). The first Operator of a Realm no longer needs anyone to create a Zitadel account by hand.

## Claiming an Invitation

Creating an account **claims** the Invitation for the new identity, before anything is sent to Zitadel:

1. The app looks up the code in instance scope, then sets the Invitation's Realm and, if it has one, its Household, as Join Household does (ADR-0025).
2. It chooses the Zitadel user ID itself, because Zitadel's `AddHumanUser` accepts one and Zitadel's `sub` is that ID. In one database transaction it records `invitation.claimed` with the OIDC issuer and that subject, and commits.
3. Only then does it call `AddHumanUser` with that ID, with the email's `returnCode` set so that Zitadel sends no email. Then it calls `CreateInviteCode` with `returnCode`, and sends the browser to Zitadel's invite page, where the person sets a password. `AddHumanUser` is idempotent for us: if a retry finds a user with that ID, that counts as success. If Zitadel is down, the claim stands and the page offers a retry.
4. After the password is set, Zitadel redirects to the users org's default redirect, which is the UI. The UI starts an ordinary sign-in. Zitadel makes the person enroll a second factor there, and then they redeem the Invitation.

The database decides a race between two people who hold the same code, so the loser never creates a Zitadel user. After a claim:

- only the claiming subject can redeem the Invitation. Anyone else gets the same error as for an unknown, expired, revoked or redeemed code;
- a second "create an account" with the code is refused, unless it is the **resume** below;
- the claim doesn't extend the expiry, and the Invitation can still be revoked;
- redemption is unchanged: it happens after signing in, in one database transaction (ADR-0017, ADR-0025).

**Resume.** Someone who claims a code and leaves before setting a credential can come back to the invite page with the same code. The app issues a new Zitadel invite code only while the claimed Zitadel user **has no authentication method**, which the adapter checks. A new code invalidates the previous link, and Zitadel itself refuses one once the user has a password. Once a credential exists, the page offers only "sign in". Until then, whoever holds the bearer code could set the credential, which is the risk ADR-0025 already accepts for a leaked code.

**Email and login name.** The person types their email and display name. The email is their Zitadel login name. It is **unverified**, and the app never trusts it (ADR-0017). Before claiming, the adapter checks whether the login name already exists in the users org. If it does, the page says to sign in instead and nothing is claimed. If two creations race past that check, Zitadel's conflict releases the claim with `invitation.claimreleased`. This reveals which emails exist in the app's own users org, but only to someone holding a valid code.

## Events and personal data

| Aggregate | New events (`io.walletaccountant.households.<aggregate>.<event>.v1`) |
|---|---|
| Invitation | `invitation.claimed` (OIDC issuer and subject), `invitation.claimreleased` |

Both events are in the Invitation's own scope: Realm scope for bootstrap, recovery and Realm invitations, Household scope for Household invitations (ADR-0030). They carry no `actorid`, because the person who claims has no User yet. The Invitation fold gains the claimed issuer and subject.

The **email goes only to Zitadel**, never into the event store. The display name goes to the Zitadel profile. The register screen fills it in from the ID token's `name` claim, and `user.registered` keeps carrying it, as ADR-0025 decided. The permanent event store gets no new personal data beyond the OIDC subject, which ADR-0017 already accepts.

## Zitadel: a users org with MFA required

The app needs write access to an IdP that also guards the homelab's infrastructure (ADR-0022), so that access is kept narrow:

- **A dedicated users org.** App users are created in their own Zitadel organisation, not the platform org that signs operators in to Grafana and Headlamp. The Wallet Accountant project is granted to that org.
- **A provisioner machine user** with `ORG_USER_MANAGER` on the users org only. A compromised app pod can create users that reach nothing but this app.
- **MFA is required** by the users org's login policy:
  - Everyone first sets a password on Zitadel's invite page, which is the only credential the platform's v1 login offers there.
  - At their first sign-in they must enroll TOTP or a security key or passkey as a second factor, and can't skip it.
  - Signing in with a passkey alone can be added later, but not when the account is created.
  - Self-registration and external IdPs stay off.
  - The app trusts the IdP for this and doesn't check the token's `amr` claim, which isn't portable between providers and isn't in Zitadel's access tokens.

The deploy repo creates the users org, its login policy and the machine user, because they need instance-level rights in Zitadel. The policy's default redirect points at the UI, so someone who has just set a password comes back to the app. The project needs no grant to the users org: it has no project check, so users of any org can sign in, and only an Admission lets them into a Realm (ADR-0017). A grant becomes necessary only if that check is ever turned on.

## Configuration

Provisioning is off unless all of these are set:

| Setting | What it is |
|---|---|
| Provisioner token | The machine user's personal access token, from a Kubernetes Secret the chart references |
| Users org ID | The org `AddHumanUser` creates people in |
| Zitadel API URL | Base URL for the API calls. Defaults to the OIDC issuer |
| Credential setup URL | Where the browser goes to set a password. For the v1 login it is `{issuer}/ui/login/user/invite?userID={userId}&loginname={loginName}&code={code}&orgID={orgId}`, the default |

The Zitadel invite code is short: 6 characters, valid for 72 hours. It works only together with the user ID, which is random and only the claimant sees, so the app never shows a claimed user's ID anywhere else.

## API

The code never appears in a URL the server logs: the UI's invite page reads it from the fragment (`/invite#<code>`), and the API takes it only in request bodies. Two endpoints need no token:

- **Looking up a code** returns its state, `open`, `claimed-pending` or `claimed-active`, and whether account creation is available. It never returns the Realm's or the Household's name. An invalid code gets the usual uniform error.
- **Creating an account** takes the code, an email and a display name, and returns the credential setup URL. Calling it again for an Invitation in `claimed-pending` is the resume.

They have no extra rate limit: codes have 256 bits, and a claim allows at most one Zitadel user per code.

## Considered Options

- **Keep the two steps.** Rejected: someone outside the household has to create a Zitadel account by hand, including for every new Realm's first Operator.
- **Turn on Zitadel self-registration** and check the code in a Zitadel Action. Rejected: the invitation rules would live in IdP scripts, and the app would depend on the IdP to gate admission, which ADR-0017 refuses.
- **The app collects the password** and passes it to Zitadel. Rejected: passwords would pass through the backend, which ADR-0010 keeps out.
- **Zitadel emails the setup link.** Rejected for now: it needs SMTP on the platform Zitadel. Showing the link directly needs nothing extra.
- **Create the Zitadel user, then claim.** Rejected: losing the race would leave an orphan Zitadel user.
- **Don't claim**, and let whoever signs in first redeem. Rejected: two people with one code could both create accounts, and a leaked code would stay usable after the account it was meant for exists.
- **Same org as the platform** with Grafana and Headlamp checking project roles. Rejected: one misconfigured app would let anyone with an Invitation sign in to the infrastructure.
- **The issuer types the invitee's email.** Rejected: it ties the Invitation to an address and ends the bearer code ADR-0025 chose.

## Consequences

- The backend calls the IdP for the first time, with a credential that can create users in one org.
- Zitadel users can be left behind: someone claims and never finishes, or the Invitation expires or is revoked after the claim. They are harmless, since they have no Admission. A sweep (ADR-0029) that deletes them would also need delete rights and can come later.
- An unverified email makes account recovery weak, because a password reset needs a working address. Sending email notifications later needs verified addresses too: SMTP on Zitadel, or verification in the app. The app can read the address from the ID token's `email` claim or from Zitadel by subject, so keeping it out of the event store doesn't prevent either.
- The invite page and the contract change in the UI repo.
