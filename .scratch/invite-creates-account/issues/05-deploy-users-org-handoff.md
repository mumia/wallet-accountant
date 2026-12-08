# 05: Handoff to wallet-accountant-deploy: the users org, MFA and the provisioner

**What to build:** in `wallet-accountant-deploy`, the platform side of ADR-0031. It needs instance-level rights in Zitadel, so it belongs in the platform setup, not the app chart.

**Blocked by:** 03

**Status:** ready-for-human

- [ ] A Zitadel organisation for Wallet Accountant users, separate from the platform org that signs people in to Grafana and Headlamp
- [ ] Its login policy:
  - force MFA, with TOTP and passkeys (U2F) as second factors;
  - passwordless passkeys allowed;
  - no self-registration;
  - no external IdPs.
- [ ] A machine user with `ORG_USER_MANAGER` on that org only, and a PAT stored SOPS-encrypted as a Secret in the app's namespace, and in 1Password
- [ ] The app's values: `identityProvisioning.enabled`, `usersOrgId`, `tokenSecret`, and the `credentialSetupUrlTemplate` the spike chose
- [ ] Check that the platform project keeps `authorizationRequired`, so users in the new org can't sign in to Grafana or Headlamp
- [ ] Runbook: where the provisioner PAT lives and how to rotate it

## Comments
