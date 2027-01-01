# 01: Contract: account creation from an Invitation

**What to build:** add the two unauthenticated operations to `api/openapi.yaml` so the UI can pin the contract. Spec: `../spec.md`. ADR-0031, "API".

**Blocked by:** realms/01

**Status:** resolved

- [x] `createInvitationLookup` (`POST /invitation-lookups`, no security):
  - request: `code`;
  - response: `state` (`OPEN`, `CLAIMED_PENDING`, `CLAIMED_ACTIVE`) and `account_creation_available`;
  - never the Realm's or Household's name. An invalid code gets the existing uniform invitation problem.
- [x] `createInvitationAccount` (`POST /invitation-accounts`, no security):
  - request: `code`, `email`, `display_name`;
  - response: 202 with no body: the email with the setup link is on its way. The link is never returned;
  - calling it again while the Invitation is `CLAIMED_PENDING` is the resume, and answers the same way. The description says the email goes to the address given first.
- [x] `invitation_code` becomes optional in `RedemptionCreation` and `Registration`. Without it, the operation redeems the Invitation the caller's identity claimed, or answers 422 `/problems/invalid-invitation` if there is none. A claimed bootstrap Invitation still needs `realm_name`
- [x] New problem types:
  - `login-name-taken` (409): sign in instead;
  - `invitation-claimed` (409): claimed by an account that already has a credential;
  - `account-creation-unavailable` (409): provisioning is off;
  - `identity-provider-unavailable` (503): Zitadel failed, and the claim stands for a retry.
- [x] The code only ever appears in request bodies, never in paths or query strings
- [x] `make generate`, with the generated ogen code and Bruno collection committed
- [x] Both new operations, and the two existing ones when `invitation_code` is missing, answer 501 `/problems/not-implemented` through `pending.go` stubs that name tickets 02 and 04
- [x] `make lint` and `make test-integration` pass
- [ ] After merge: annotated tag on the merge commit, then tell the UI repo (ticket 06)

## Comments

- **Done (agent, 2026-12-31).** Contract in `api/openapi.yaml`, regenerated ogen code and Bruno collection.
  - Stubs are in `internal/households/adapters/http/pending.go`; redeeming without a code goes through `registerClaimed` and `redeemClaimed` there. `invitation_accounts_pending_integration_test.go` has one case per stub, and tickets 02 and 04 delete theirs.
  - The two new operations are the first with `security: []`. An `Idempotency-Key` belongs to the caller's OIDC identity, so they declare none: both are safe to repeat. `contract_test.go` checks that, and that no other operation overrides security. The Bruno generator sends them without sign-in.
  - Details the ticket leaves open: `email` is at most 200 characters, and a blank `display_name` gets the existing 422 `/problems/invalid-user`.
  - Until ticket 02, a request without `invitation_code` gets 501 instead of the 400 it got before.
