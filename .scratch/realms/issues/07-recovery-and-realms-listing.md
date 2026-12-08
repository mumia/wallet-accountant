# 07: Recovery codes and the `realms` run mode

**What to build:**
- `bootstrap --realm <id>` on a Realm with an Operator issues a recovery code that promotes whoever redeems it.
- A read-only run mode lists Realms, so whoever runs the deployment can find the ID.

Spec: user stories 5 and 6. ADR-0030, "Creating a Realm".

**Blocked by:** 04

**Status:** ready-for-agent

- [ ] **`bootstrap --realm <id>`** once the bootstrap code is redeemed:
  - issues the Realm's recovery Invitation, one stream per Realm, derived from its ID;
  - running it again reissues it, so only one recovery code is valid;
  - the code is printed with `fmt` and expires after 24 hours;
  - no actor, `issuedby: operator`.
- [ ] **Redeeming a recovery code:**
  - grants the Admission if needed;
  - promotes the redeemer (an Operator already gets 409 and the code stays unused);
  - raises `OPERATOR_PROMOTED` with no `promoted_by`;
  - never demotes anyone.
- [ ] **`realms` run mode:** prints ID, name (or `(unnamed)`) and creation time per Realm, in instance scope, read-only
- [ ] **Make targets:** `make local-realms` and `make prod-realms`
- [ ] Run-mode tests cover reissuing the bootstrap code, issuing and reissuing a recovery code, an unknown ID, and the listing
- [ ] `docs/architecture/consistency.md` updated
- [ ] `make lint` and `make test-integration` pass

## Comments
