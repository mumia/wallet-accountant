# 01: Contract: account creation from an Invitation

**What to build:** add the two unauthenticated operations to `api/openapi.yaml` so the UI can pin the contract. Spec: `../spec.md`. ADR-0031, "API".

**Blocked by:** realms/01

**Status:** ready-for-agent

- [ ] `createInvitationLookup` (`POST /invitation-lookups`, no security):
  - request: `code`;
  - response: `state` (`OPEN`, `CLAIMED_PENDING`, `CLAIMED_ACTIVE`) and `account_creation_available`;
  - never the Realm's or Household's name. An invalid code gets the existing uniform invitation problem.
- [ ] `createInvitationAccount` (`POST /invitation-accounts`, no security):
  - request: `code`, `email`, `display_name`;
  - response: 202 with no body: the email with the setup link is on its way. The link is never returned;
  - calling it again while the Invitation is `CLAIMED_PENDING` is the resume, and answers the same way. The description says the email goes to the address given first.
- [ ] `invitation_code` becomes optional in `RedemptionCreation` and `Registration`. Without it, the operation redeems the Invitation the caller's identity claimed, or answers 422 `/problems/invalid-invitation` if there is none. A claimed bootstrap Invitation still needs `realm_name`
- [ ] New problem types:
  - `login-name-taken` (409): sign in instead;
  - `invitation-claimed` (409): claimed by an account that already has a credential;
  - `account-creation-unavailable` (409): provisioning is off;
  - `identity-provider-unavailable` (503): Zitadel failed, and the claim stands for a retry.
- [ ] The code only ever appears in request bodies, never in paths or query strings
- [ ] `make generate`, with the generated ogen code and Bruno collection committed
- [ ] Both new operations, and the two existing ones when `invitation_code` is missing, answer 501 `/problems/not-implemented` through `pending.go` stubs that name tickets 02 and 04
- [ ] `make lint` and `make test-integration` pass
- [ ] After merge: annotated tag on the merge commit, then tell the UI repo (ticket 06)

## Comments
