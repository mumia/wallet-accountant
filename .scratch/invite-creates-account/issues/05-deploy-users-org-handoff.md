# 05: Handoff to wallet-accountant-deploy: the users org, MFA and the provisioner

**What to build:** in `wallet-accountant-deploy`, the platform side of ADR-0031. It needs instance-level rights in Zitadel, so it belongs in the platform setup, not the app chart.

**Blocked by:** —

**Status:** ready-for-human

- [ ] A Zitadel organisation for Wallet Accountant users, separate from the platform org that signs people in to Grafana and Headlamp
- [ ] Its login policy:
  - force MFA, with TOTP and U2F as second factors, and `mfaInitSkipLifetime: 0s`;
  - passwordless passkeys allowed, which people can add after signing up;
  - `defaultRedirectUri` set to the UI's `/invite/done`, so someone who has just set a password comes back to the app;
  - no self-registration;
  - no external IdPs.
- [ ] A machine user with `ORG_USER_MANAGER` on that org only, and a PAT in a Secret in the app's namespace. The setup Job creates both, in both clusters
- [ ] The app's values: `identityProvisioning.enabled`, `usersOrgId`, `tokenSecret`
- [ ] No project grant is needed: the Wallet Accountant project has no project check (ticket 03)
- [ ] Check that the platform project keeps `authorizationRequired`, so users in the new org can't sign in to Grafana or Headlamp
- [ ] Zitadel's SMTP provider is active (it is in production since 2026-12-09, ADR-0004 there), and a setup email sent from the users org arrives
- [ ] The local cluster gets a test mailbox (Mailpit): an SMTP server for Zitadel and a web page and API to read the mail. Its image goes in `images.lock`, and Zitadel's local SMTP provider points at it. ADR-0004 there says the local cluster sends no mail, so amend it
- [ ] The alert from ticket 07, once its metric exists
- [ ] Runbook: where the provisioner PAT lives and how to rotate it, and how to reset a lost second factor
- [ ] MFA for everyone in the production Zitadel, through its default login policy, not only for the users org

## Comments

- 2027-01-01, decided with the user. Details are in the deploy repo's `docs/invite-account-creation-handoff.md`:
  - The PAT is not in SOPS or 1Password: the Job can always create a new one. It expires in 2099 and is rotated by hand.
  - The one Job also sets up the local cluster, so ticket 04 doesn't.
  - MFA is forced for every user of the production Zitadel. Locally only the users org forces it, because the automated sign-ins skip the prompt.
  - The alert from ticket 07 repeats every 4 days, not weekly.
- 2027-01-01, from ticket 07, **the alert's metric exists.** It needs a chart release with ticket 07.
  - **The metric** is the gauge `households.identities.never_joined`, with no labels of its own. In Prometheus it should be `households_identities_never_joined`; check the name there first, because it was worked out from the OTLP naming rules and not seen in a cluster. It is sent from the first sweep on, at the worker's start, so 0 is a value and not a gap.
  - **The rule:** `max(max_over_time(households_identities_never_joined[3h])) > 0`. The range covers a restart while Zitadel is down, when the gauge is missing until a sweep succeeds. The alert then resolves up to 3 hours after the last user is dealt with.
  - **Repeat:** every 4 days (`repeat_interval: 96h`) on a child route for this alert, instead of every 12 hours.
  - **Runbook:** find the log line "identity has a credential but never joined" of the last hour. Its `identity_id` is the Zitadel user ID. Delete that user in Zitadel, or send the person a new Invitation. Once the user is deleted, the next sweep records it and the count goes down. The new Invitation has to be redeemed by signing in with the account they have; the count goes down once they join.
  - **A second alert, for a sweep that keeps failing.** The gauge `households.identities.last_successful_sweep` is the Unix time of the last run with no failure, and 0 from the worker's start until the first one. In Prometheus it should be `households_identities_last_successful_sweep_seconds`; check that name too.
    - Rule: `time() - max(max_over_time(households_identities_last_successful_sweep_seconds[1d])) > 86400`, with `for: 1h`. The range keeps a restart during an outage from firing it early. The usual repeat is fine.
    - Runbook: the worker's log line "periodic task failed" with `task=households.unused-identities` says why. Look at whether Zitadel is up and whether the provisioner's token still works.
    - It doesn't fire when the worker sends no metrics at all.
  - With `app.runModes: [api, worker]` both Deployments now get the provisioner's token, so both need a restart after rotating it.
