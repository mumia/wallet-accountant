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
- [ ] A machine user with `ORG_USER_MANAGER` on that org only, and a PAT stored SOPS-encrypted as a Secret in the app's namespace, and in 1Password
- [ ] The app's values: `identityProvisioning.enabled`, `usersOrgId`, `tokenSecret`. The default `credentialSetupUrlTemplate` already fits the v1 login
- [ ] No project grant is needed: the Wallet Accountant project has no project check (ticket 03)
- [ ] Check that the platform project keeps `authorizationRequired`, so users in the new org can't sign in to Grafana or Headlamp
- [ ] Runbook: where the provisioner PAT lives and how to rotate it

## Comments
