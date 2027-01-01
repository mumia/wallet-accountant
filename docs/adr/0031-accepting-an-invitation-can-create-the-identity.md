# Accepting an Invitation can create the identity

Until now, someone invited had to get an account in Zitadel first, made by hand because self-registration is off (ADR-0022), and only then sign in and redeem their Invitation (ADR-0017). Now the invite page also offers **Create an account**. The backend creates the identity in the IdP, Zitadel lets the person set their own credential, and they then sign in and redeem the Invitation as before. The person sees one flow instead of two steps owned by two different people.

This amends ADR-0010, ADR-0017, ADR-0022 and ADR-0025, and is built into ADR-0030.

## Account creation is an optional adapter

Account creation sits behind an **identity provisioning port** with a Zitadel adapter. The backend still never sees a password, a passkey or a TOTP secret (ADR-0010): it creates a user with no credential, and the IdP emails them a link to its own page to set one. When provisioning is not configured, as with any other OIDC provider, the invite page offers only "sign in, then redeem", which is today's flow. ADR-0010's promise that any OIDC provider works still holds. The adapter is an extra, and the app never depends on it to decide admission: only redeeming an Invitation admits anyone (ADR-0017).

It works for every kind of Invitation: bootstrap, recovery, to the Realm and to a Household (ADR-0030). The first Operator of a Realm no longer needs anyone to create a Zitadel account by hand.

## Claiming an Invitation

Creating an account **claims** the Invitation for the new identity, before anything is sent to Zitadel:

1. The app looks up the code in instance scope, then sets the Invitation's Realm and, if it has one, its Household, as Join Household does (ADR-0025).
2. It chooses the Zitadel user ID itself, because Zitadel's `AddHumanUser` accepts one and Zitadel's `sub` is that ID. In one database transaction it records `invitation.claimed` with the OIDC issuer and that subject, and commits.
3. Only then does it call `AddHumanUser` with that ID, with the email's `returnCode` set so that Zitadel sends no separate verification email. Then it calls `CreateInviteCode` with `sendCode`, and Zitadel **emails the person a link** to its invite page. The app never sees the link or its code, and the invite page says to check the email. If a retry finds a user with that ID, that counts as success. If Zitadel is down, the claim stands and the page offers a retry.
4. The person opens the link and sets a password. Zitadel then redirects to the users org's default redirect, which is the UI. The UI starts an ordinary sign-in. Zitadel makes the person enroll a second factor there, and then they redeem the Invitation.

The database decides a race between two people who hold the same code, so the loser never creates a Zitadel user. After a claim:

- only the claiming subject can redeem the Invitation, and they redeem it **without the code**: signed in, they redeem the Invitation their identity claimed. The link may be opened in another tab or on another device, where the UI no longer has the code. Anyone else gets the same error as for an unknown, expired, revoked or redeemed code;
- a second "create an account" with the code is refused, unless it is the **resume** below;
- the claim doesn't extend the expiry, and the Invitation can still be revoked;
- redemption is otherwise unchanged: it happens after signing in, in one database transaction (ADR-0017, ADR-0025).

**Resume.** Someone who claims a code and leaves before setting a password can come back to the invite page with the same code. The app has Zitadel send a new email only while the claimed Zitadel user **has no authentication method**, which the adapter checks. The email always goes to the address given first, whatever the resume request says, unless Zitadel never got to create the user. A new email invalidates the previous link, and Zitadel itself refuses one once the user has a password. Once a credential exists, the page offers only "sign in". After a claim, a leaked code can therefore only cause another email to the claimant.

**Email and login name.** The person types their email and display name. The email is their Zitadel login name. It is **verified by construction**: the only way to set the first password is through the link sent to it, and Zitadel marks the address as verified when the link's code is used. Zitadel does the same for a code it returns to the caller, so the app must never use `returnCode` for the invite code: that would mark an address as verified that nobody proved. The app still decides nothing by the email (ADR-0017). Before claiming, the adapter checks whether the login name already exists in the users org. If it does, the page says to sign in instead and nothing is claimed. If two creations race past that check, Zitadel's conflict releases the claim with `invitation.claimreleased`. This reveals which emails exist in the app's own users org, but only to someone holding a valid code.

## Events and personal data

| Aggregate | New events (`io.walletaccountant.households.<aggregate>.<event>.v1`) |
|---|---|
| Invitation | `invitation.claimed` (OIDC issuer and subject), `invitation.claimreleased`, `invitation.identitydeleted` (OIDC issuer and subject) |

These events are in the Invitation's own scope: Realm scope for bootstrap, recovery and Realm invitations, Household scope for Household invitations (ADR-0030). They carry no `actorid`, because the person who claims has no User yet. The Invitation fold gains the claimed issuer and subject. An instance-scope lookup from issuer and subject to the claimed Invitation, next to the code lookup, is what redeeming without the code reads.

The **email goes only to Zitadel**, never into the event store. The display name goes to the Zitadel profile. The register screen fills it in from the `name` claim of the userinfo endpoint (`profile` scope), because Zitadel doesn't put it in the ID token, and `user.registered` keeps carrying it, as ADR-0025 decided. The permanent event store gets no new personal data beyond the OIDC subject, which ADR-0017 already accepts.

## Zitadel: a users org with MFA required

The app needs write access to an IdP that also guards the homelab's infrastructure (ADR-0022), so that access is kept narrow:

- **A dedicated users org.** App users are created in their own Zitadel organisation, not the platform org that signs operators in to Grafana and Headlamp.
- **A provisioner machine user** with `ORG_USER_MANAGER` on the users org only. The role can create, change and delete that org's users, so a compromised app pod could take over or delete app accounts, but it can't reach the platform org.
- **MFA is required** by the users org's login policy:
  - Everyone first sets a password on Zitadel's invite page, reached from the email, which is the only credential the platform's v1 login offers there.
  - At their first sign-in they must enroll TOTP or a security key or passkey as a second factor, and can't skip it.
  - Signing in with a passkey alone can be added later, but not when the account is created.
  - Self-registration and external IdPs stay off.
  - The app trusts the IdP for this and doesn't check the token's `amr` claim, which isn't portable between providers and isn't in Zitadel's access tokens.

The deploy repo creates the users org, its login policy and the machine user, because they need instance-level rights in Zitadel. The policy's default redirect points at the UI, so someone who has just set a password comes back to the app. The project needs no grant to the users org: it has no project check, so users of any org can sign in, and only an Admission lets them into a Realm (ADR-0017). A grant becomes necessary only if that check is ever turned on.

## Unused identities

A Zitadel user is left behind when someone claims and never finishes, or when the Invitation expires or is revoked after the claim. They can enter no Realm, but they hold a login name and personal data. Every user the app creates has an `invitation.claimed`, so an hourly sweep, `households.unused-identities` (ADR-0029), finds them from the folds. It never lists Zitadel's users, so it can't touch one the app didn't create. It considers claims that were neither redeemed nor released, whose Invitation has expired or been revoked, and whose identity has no User. A claim that a reissued bootstrap or recovery code ended counts as well: the fold keeps it aside until its identity is deleted. Claims of an issuer other than the configured one are left alone, because this Zitadel would say their users don't exist.

| Zitadel user | What happens |
|---|---|
| No authentication method, 7 days after the claim | Deleted in Zitadel, then `invitation.identitydeleted` is recorded |
| Has one, 30 days after the claim | Kept, and counted in a metric that raises an alert. The operator decides |
| Already gone from Zitadel, 7 days after the claim | `invitation.identitydeleted` is recorded |

By 7 days every link is dead: the last one can be sent when the Invitation expires, 24 hours after it was issued, and lives 72 hours. An identity with a password is kept because its owner may be waiting for a new Invitation. Anyone who ever joined has a User, so losing every Admission doesn't delete or report them.

The Zitadel calls run outside any database transaction. If recording fails after a deletion, the next run finds the user gone and records it. The sweep covers Invitations in Realm and in Household scope: the code lookup row marks those with such claims, so it finds them in instance scope and enters only their scopes. It doesn't run when provisioning is off. When a run fails partly, the metric never goes down, so a Zitadel that is down doesn't resolve the alert. A second metric, the time of the last run that succeeded in full, raises an alert when runs keep failing.

## Configuration

Provisioning is off unless the token and the org ID are both set. It also needs an active SMTP provider in Zitadel: without one the link never arrives. Production has one since 2026-12-09 (the deploy repo's ADR-0004), and the local cluster sends to a test mailbox.

| Setting | What it is |
|---|---|
| Provisioner token | The machine user's personal access token, from a Kubernetes Secret the chart references |
| Users org ID | The org `AddHumanUser` creates people in |
| Zitadel API URL | Base URL for the API calls. Defaults to the OIDC issuer. Zitadel builds the emailed link from the origin it is called at, so this must be the public address |

The Zitadel invite code is short: 6 characters, valid for 72 hours. It works only together with the user ID, which is random and appears only in the email, so the app never shows a claimed user's ID anywhere else.

## API

The code never appears in a URL the server logs: the UI's invite page reads it from the fragment (`/invite#<code>`), and the API takes it only in request bodies. Two endpoints need no token:

- **Looking up a code** returns its state, `open`, `claimed-pending` or `claimed-active`, and whether account creation is available. It never returns the Realm's or the Household's name. An invalid code gets the usual uniform error.
- **Creating an account** takes the code, an email and a display name, and answers that the email is on its way, never with the link. Calling it again for an Invitation in `claimed-pending` is the resume.

Guessing needs no extra rate limit: codes have 256 bits, and a claim allows at most one Zitadel user per code. Emails do: the app requests at most one a minute per Invitation.

Redeeming and registering keep their endpoints, and their code becomes optional. Without it they redeem the Invitation the caller's identity claimed, and answer the uniform error if there is none.

## Considered Options

- **Keep the two steps.** Rejected: someone outside the household has to create a Zitadel account by hand, including for every new Realm's first Operator.
- **Turn on Zitadel self-registration** and check the code in a Zitadel Action. Rejected: the invitation rules would live in IdP scripts, and the app would depend on the IdP to gate admission, which ADR-0017 refuses.
- **The app collects the password** and passes it to Zitadel. Rejected: passwords would pass through the backend, which ADR-0010 keeps out.
- **Show the setup link in the browser** instead of emailing it. This was the first decision (2026-12-08), when Zitadel couldn't send mail. Rejected on 2026-12-31: Zitadel would mark an address as verified that nobody proved, and whoever held a leaked code could set the credential.
- **Verify the email in a separate step** after sign-up. Rejected: it's a second email and a step people can leave unfinished.
- **Ask for the code again after the email.** Rejected: people would have to find the Invitation again whenever the link opens elsewhere. Only the claimant can redeem, so the code adds little.
- **Create the Zitadel user, then claim.** Rejected: losing the race would leave an orphan Zitadel user.
- **Don't claim**, and let whoever signs in first redeem. Rejected: two people with one code could both create accounts, and a leaked code would stay usable after the account it was meant for exists.
- **Same org as the platform** with Grafana and Headlamp checking project roles. Rejected: one misconfigured app would let anyone with an Invitation sign in to the infrastructure.
- **The issuer types the invitee's email.** Rejected: it ties the Invitation to an address and ends the bearer code ADR-0025 chose.

## Consequences

- The backend calls the IdP for the first time, with a credential that can create, change and delete users in one org.
- Creating an account depends on email being delivered. Zitadel queues the email, so the app can't tell whether it arrived.
- A mistyped address is fixed by issuing a new Invitation. If the address belongs to someone else, that person could finish the account and join, as if the Invitation had been sent to them. Revoking the Invitation stops it.
- Password resets and later email notifications can rely on the address. The app can read it from the userinfo endpoint's `email` claim or from Zitadel by subject, so keeping it out of the event store doesn't prevent either.
- Zitadel users can be left behind, and a sweep deals with them ("Unused identities").
- The invite page and the contract change in the UI repo.
