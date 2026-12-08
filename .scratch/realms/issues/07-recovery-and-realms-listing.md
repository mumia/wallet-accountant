# 07: Recovery codes and the `realms` run mode

**What to build:**
- `bootstrap --realm <id>` on a Realm with an Operator issues a recovery code that promotes whoever redeems it.
- A read-only run mode lists Realms, so whoever runs the deployment can find the ID.

Spec: user stories 5 and 6. ADR-0030, "Creating a Realm".

**Blocked by:** 04

**Status:** resolved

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

- **Done (agent).**
  - **Domain.** The recovery Invitation is one stream per Realm (`app.RecoveryInvitationID`, a v5 UUID of the Realm's ID in its own namespace). `IssueInvitation` of kind `recovery` is accepted even once the stream was redeemed: it records `invitation.reissued`, and the fold's `InvitationReissued` now clears `RedeemedBy`/`RedeemedAt`, so the stream is unredeemed again with only the new code valid. A bootstrap Invitation is still refused once redeemed (only recovery is reissuable after redemption). Decider tests in `domain/invitation_test.go`.
  - **App.** `Realms.ReissueBootstrap` became `Realms.Reissue`: it reissues the bootstrap Invitation while unredeemed, and on `ErrInvitationAlreadyRedeemed` issues or reissues the recovery Invitation in the same transaction (`BootstrapCode.Recovery` says which). `ErrBootstrapRefused` is gone. `Realms.Registry` lists the registry in instance scope through the new `RealmLookups.Registry` (read only). `Users.redeem` handles `KindRecovery`: Admission granted if needed, `PromoteOperator` (an Operator records nothing → `app.ErrAlreadyOperator`, rolled back, code unused), then `RaiseOperatorPromoted` with no `PromotedBy`. `UserAggregates` gained `Notifications`. The `realm.operatorpromoted` event's actor is the redeemer (the transaction's actor); the Notification names no promoter.
  - **HTTP.** `createRedemption` answers 409 **`/problems/already-operator`** for an Operator redeeming their Realm's recovery code; the spec says only "409", so this is a new problem type, documented in the contract's `createRedemption` description (and the recovery bullet of both redemption operations now says nobody is demoted and `OPERATOR_PROMOTED` has no `promoted_by`). Generated code and Bruno regenerated. `createRegistration` can't reach it: an Operator is admitted, so gets `already-registered`.
  - **Run modes.** `bootstrap --realm <id>` prints `realm: <id>` and "Recovery Invitation code (…)" with the indented code for a recovery code. New `realms` run mode (`wiring.ModeRealms`) prints a tabwriter table `ID NAME CREATED` (name `(unnamed)` until founded, creation time RFC 3339 UTC), and takes no arguments. `apitest.Bootstrap.Recovery` and `apitest.App.RunRealms` for tests.
  - **Tests.** `internal/wiring/bootstrap_integration_test.go`: reissuing the bootstrap code then getting a recovery code once redeemed; two recovery codes (only the newest works, no actor, `issuedby: operator`), redeemed by a new identity through `createRegistration`, then reissued after redemption and redeemed again; unknown ID (unchanged); the listing (named, unnamed, creation time, no events recorded, arguments refused). `internal/households/adapters/http/recovery_integration_test.go`: an admitted User promoted without a second Admission, Ana still an Operator, every Operator notified with no `promoted_by`; a User of another Realm admitted and promoted; an Operator gets 409 with nothing recorded and the code still usable; a rebuild keeps it.
  - **Ops.** `make local-realms` and `make prod-realms` (`operator-pod.sh realms`; REALM is refused for it); chart schema `operatorPod.mode` allows `realms` (the template already passes `--realm` only for bootstrap), README/values comments updated; chart test `TestTheRealmsPodTakesNoRealm` and the operator-pod script test `TestRealmsRunsItsOwnPod`. `local-smoke`: the "refused after redemption" step is now "a recovery code once redeemed" (checks the recovery code is printed and that redeeming it as the Realm's Operator answers 409 `already-operator`), plus a `make local-realms` step (the Realm listed with its name) and a `make local-bootstrap REALM=<unknown>` step that must fail (keeps the "a failed run's exit code reaches make" check). **Cluster targets were not run here** (`local-smoke`, `local-realms`, `prod-realms`); their unit tests pass.
  - No migration needed.
  - `docs/architecture/consistency.md`: the reissue row updated, new rows "Issue recovery Invitation" and "List Realms", and the recovery step added to Redeem Invitation.
