# 03: List, read and rename Realms

**What to build:** a User lists the Realms they're admitted to and reads one, and an Operator renames theirs. This also adds the shared "Operator required" check the later tickets reuse. Spec: user stories 7, 9 and 11.

**Blocked by:** 02

**Status:** resolved

- [ ] `listRealms`: the caller's Admissions, each with the Realm's name and `is_operator`. Unnamed Realms never appear
- [ ] `getRealm`: 404 when the caller has no Admission
- [ ] `changeRealm`: Operators only (403 `operator-required` otherwise). Records `realm.renamed` with the trimmed name, and refuses a blank one (422)
- [ ] One shared middleware or helper for the Operator check, used by every Operator-only operation
- [ ] `docs/architecture/consistency.md` updated
- [ ] HTTP tests: another Realm answers 404, a non-Operator gets 403, and renaming is trimmed
- [ ] The 501 stubs for these operations are deleted
- [ ] `make lint` and `make test-integration` pass

## Comments

- **Done (agent).**
  - **The shared Operator check (tickets 04–06: use this).** `realmAccess` in `internal/households/app/realm_access.go`:
    - `inRealm(ctx, id, fn)` resolves the caller in instance scope, sets the transaction to the path's Realm and checks the Admission. Unregistered → `ErrRegistrationRequired`, not admitted → `ErrRealmNotFound`. `Households.inRealm` (createHousehold, listHouseholds) now delegates to it.
    - `asOperator(ctx, id, fn)` is `inRealm` plus `RealmLookups.IsOperator`; a non-Operator gets `app.ErrOperatorRequired`. fn gets `(ctx, tx, realm, operator)`, with the Operator as the transaction's actor.
    - Build one from any service with `realmAccess{store, users: Lookups, realms: RealmLookups}` (see `Realms.access()`).
    - In the HTTP adapter, `internal/households/adapters/http/realms.go`: `realmNotVisible(err)` → 404 (`ErrRealmNotFound` or `ErrRegistrationRequired`: every operation under `/realms/{realm_id}` answers an Unregistered caller 404), and `operatorRequired()` builds the 403 `/problems/operator-required` (`OperatorRequiredType`). Check `realmNotVisible` before `ErrOperatorRequired`.
  - **Service.** `app.Realms` gained `List`, `Get` and `Rename`, and `NewRealms` now takes `Lookups` and `RealmLookups`. `wiring.Contexts.Realms` is wired into `householdshttp.NewHandler(users, households, realms)`.
  - **Lookups.** `RealmLookups` gained `IsOperator` and `AdmittedTo`: the Realm's name, `is_operator` and `granted_at`, in the transaction's Realm.
  - **listRealms** lists the registry in instance scope, then calls `AdmittedTo` in each Realm's scope, as the exploration notes suggested; there is no cross-Realm index. It leaves out unnamed Realms and sorts by `granted_at`. A User with no Admission gets 403 `registration-required`, as the contract says.
  - **getRealm** answers 404 to a caller with no Admission, an unknown Realm, and an Unregistered caller.
  - **changeRealm** goes through `asOperator`.
    - It records `realm.renamed` (`RealmRenamedType`, `domain.RenameRealm`/`RealmRenamed`) with the trimmed name and the Operator as actor.
    - A blank name gets 422 `/problems/invalid-realm`, and the same name records nothing.
    - The fold's `Save` also updates the registry's name, so the `realms` run mode (ticket 07) sees the rename.
  - **Tests.**
    - Decider tests in `domain/realm_test.go`.
    - HTTP tests in `adapters/http/realms_integration_test.go`: listing order and is_operator, unnamed/other Realms left out, 403 Unregistered on list, 404 for another/unknown Realm and an Unregistered caller on get, an Operator of one Realm 404 on another, a non-Operator 403 with the name unchanged, trimming with the event's data and actor, blank 422, and the same name recording nothing.
    - Its `foundRealm` helper creates a Realm and founds it as a given token, which makes that User an Operator.
    - The three ticket-03 cases are gone from `realms_pending_integration_test.go`, and the stubs from `pending.go`.
    - `getRealm` and `changeRealm` are off `pendingOperations` in `internal/wiring/realm_isolation_integration_test.go`, so they must now answer 404 under another or an unknown Realm. Tickets 04–06 remove their own operations from that list too.
  - `docs/architecture/consistency.md`: new row "Rename Realm (`changeRealm`)", which also describes the two reads.
- **Follow-up (code review of the Realms PR): per-Realm queries on every User resolution.** `admittedAnywhere` (`internal/households/app/users.go`), which every request from a registered caller runs, and `Realms.List` set each Realm's scope in turn and query its `admissions`: O(number of Realms) round trips per request. `admittedAnywhere` already stops at the first Realm the User is admitted to; nothing cheaper was obvious. An instance-scope index of who is admitted where is ruled out, since ADR-0030 keeps instance scope to users, the identity lookup, the code lookup and the Realm registry. Revisit if the number of Realms grows past a handful: for example, start with the Realm the request's path names, or a single statement that loops over the Realms server side (a `SECURITY INVOKER` function setting `app.realm_id` per Realm), which keeps row-level security but saves the round trips.
