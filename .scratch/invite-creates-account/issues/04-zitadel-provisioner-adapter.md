# 04: Zitadel identity provisioner and chart wiring

**What to build:** the Zitadel adapter for `IdentityProvisioner`, its configuration, and the chart values that turn it on. ADR-0031, "Zitadel: a users org with MFA required" and "Configuration".

**Blocked by:** 02

**Status:** ready-for-agent

- [ ] The adapter follows ticket 03's Answer:
  - `AddHumanUser` with our ID and `email.returnCode`;
  - `CreateInviteCode` with `returnCode`;
  - `GET …/authentication_methods` for `HasAuthMethod`;
  - the `loginNameQuery` search for `LoginNameExists`.

  On a retry, a 400 `COMMAND-7yiox1isql` for our own ID counts as success once `GET /v2/users/{id}` confirms the login name. A 409 `V3-DKcYh` is a taken login name
- [ ] Configuration, off unless the token and the org ID are both set:
  - `WA_IDP_PROVISIONING_TOKEN`;
  - `WA_IDP_USERS_ORG_ID`;
  - `WA_IDP_API_URL`, defaulting to the OIDC issuer;
  - `WA_IDP_CREDENTIAL_SETUP_URL_TEMPLATE`.

  When it's off, the disabled provisioner is used.
- [ ] Chart: an `identityProvisioning` block with `enabled`, `usersOrgId`, `tokenSecret {name, key}`, `apiUrl` and `credentialSetupUrlTemplate`, which defaults to the v1 invite URL from ticket 03. Update the schema, README and helm tests
- [ ] Local: `deploy/local` creates the users org, its login policy with forced MFA and a default redirect to the UI's `/invite/done`, and the provisioner machine user, mirroring ticket 05. `make local-smoke` covers "create an account, set a credential, redeem"
- [ ] The token never appears in logs or telemetry
- [ ] `make lint`, `make test-integration` and the helm tests pass

## Comments
