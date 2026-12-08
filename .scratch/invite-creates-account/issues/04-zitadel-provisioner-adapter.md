# 04: Zitadel identity provisioner and chart wiring

**What to build:** the Zitadel adapter for `IdentityProvisioner`, its configuration, and the chart values that turn it on. ADR-0031, "Zitadel: a users org with MFA required" and "Configuration".

**Blocked by:** 02, 03

**Status:** needs-triage

- [ ] The adapter calls Zitadel's v2 user API with the provisioner token, in the users org, using the URLs and calls the spike settled. It treats "already exists" as success
- [ ] Configuration, off unless the token and the org ID are both set:
  - `WA_IDP_PROVISIONING_TOKEN`;
  - `WA_IDP_USERS_ORG_ID`;
  - `WA_IDP_API_URL`, defaulting to the OIDC issuer;
  - `WA_IDP_CREDENTIAL_SETUP_URL_TEMPLATE`.

  When it's off, the disabled provisioner is used.
- [ ] Chart: an `identityProvisioning` block with `enabled`, `usersOrgId`, `tokenSecret {name, key}`, `apiUrl` and `credentialSetupUrlTemplate`. Update the schema, README and helm tests
- [ ] The setup Job grants the Wallet Accountant project to `usersOrgId` when it's set. Re-running it is safe
- [ ] Local: `deploy/local` creates the users org, its login policy with forced MFA, and the provisioner machine user, mirroring ticket 05. `make local-smoke` covers "create an account, set a credential, redeem"
- [ ] The token never appears in logs or telemetry
- [ ] `make lint`, `make test-integration` and the helm tests pass

## Comments
