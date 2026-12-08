# 04: Admissions list, promoting and demoting Operators, and Realm Notifications

**What to build:**
- Operators list who is admitted and promote or demote Operators.
- Notifications gain Realm scope, so every Operator hears about each change.

Spec: user stories 12–14 and 18. ADR-0030, "Operators".

**Blocked by:** 03

**Status:** resolved

- [ ] `listAdmissions`: Operators only. Returns `user_id`, `display_name`, `admitted_at` and `is_operator`
- [ ] **`promoteOperator`:**
  - needs an Admission (404 otherwise);
  - promoting an Operator again changes nothing and answers 204;
  - records `realm.operatorpromoted` with the caller as actor.
- [ ] **`demoteOperator`:**
  - any Operator can demote any Operator, themselves included;
  - the last one gets 409 `last-operator`;
  - demoting a non-Operator answers 404;
  - records `realm.operatordemoted`.
- [ ] **Realm-scope Notifications:**
  - a Notification can carry a Realm and no Household (a migration, if ticket 02 didn't already allow it);
  - `listRealmNotifications` and `markRealmNotificationRead` are for Operators only, and read is per caller as today;
  - `OPERATOR_PROMOTED` and `OPERATOR_DEMOTED` are raised in the same transaction.
- [ ] Decider tests cover the last Operator rule and that promoting needs an Admission
- [ ] `docs/architecture/consistency.md` updated
- [ ] The 501 stubs for these operations are deleted
- [ ] `make lint` and `make test-integration` pass

## Comments

- **Done (agent).**
  - **Domain.** `DemoteOperator` / `RealmOperatorDemoted` (`realm.operatordemoted`, `RealmOperatorDemotedType`) on the Realm Decider: a non-Operator gets `ErrNotAnOperator`, the last one `ErrLastOperator`; demoting drops the User from `Operators` and `PromotedAt`. The Notification Decider gains `RaiseOperatorPromoted{MemberID, PromotedBy}` and `RaiseOperatorDemoted{MemberID, DemotedBy}`, kinds `operator_promoted` / `operator_demoted` (`promotedby` / `demotedby` in the event). `ADMISSION_REVOKED` is left to ticket 06.
  - **App.** `Realms.Admissions`, `Promote` and `Demote` go through `realmAccess.asOperator`. `Promote` reads the target's Admission (`RealmLookups.IsAdmitted`) and maps `domain.ErrNotAdmitted` to `app.ErrNotAdmitted` (404 for a User of another Realm or no User). Both raise their Realm Notification in the same transaction through `Realms.raise`, only when the Realm recorded an event, so promoting an Operator again raises nothing. `NewRealms` now takes a `NotificationAggregate` after the Invitation one. `Notifications.ListRealm` / `MarkRealmRead` use `asOperator` too (`Notifications.access()` builds the `realmAccess` from its `Households`); the read logic is shared with the Household `MarkRead`.
  - **Storage.** Migration `000040_realm_notifications.up.sql` (renumbered from 000039 on merge, after ticket 05) adds `realm_notifications` and `realm_notification_reads`, Realm-scope tables with the `realm_isolation` policy (classified as Realm-isolated in the migration test, covered by `AssertRealmIsolation` in `adapters/postgres/rls_integration_test.go`). I chose separate tables over a nullable `household_id` on `notifications`, so that the Household policy and its composite FK stay as ticket 02 made them. `revoked_by` is already a column, for ticket 06. `NotificationFolds` and `NotificationReader` pick the Realm tables when the transaction is set to a Realm and no Household (`realmLevel`), so the same aggregate, rebuild target and events serve both; Realm Notification events carry `realmid` only. `nameUsers` now names `promoted_by` and `demoted_by` too. `RealmLookups.Admissions` lists the Realm's Admissions, oldest first, with display names read in instance scope.
  - **HTTP.** `adapters/http/operators.go` (listAdmissions, promoteOperator, demoteOperator, `LastOperatorType` = `/problems/last-operator`) and the two Realm Notification handlers in `notifications.go`; the 501 stubs, their cases in `realms_pending_integration_test.go` and their `pendingOperations` entries are gone.
  - **Tests.** Decider tests in `domain/realm_test.go` (last Operator, not an Operator, demoted state, promote again after demotion; promoting needs an Admission was already there) and `domain/notification_test.go`. HTTP tests in `adapters/http/operators_integration_test.go`: listing oldest first with names and `is_operator`; 403 for a non-Operator on all five operations with nothing changed; promotion with event data and actor, again records nothing, 404 for another Realm's User and an unknown one; demoting another and oneself, 409 last Operator with nothing recorded, 404 for a non-Operator; every Operator sees both kinds newest first with names, a demoted Operator loses access; read state per Operator; Realm and Household Notifications kept apart (neither list nor mark-read crosses); a rebuild keeps Operators and Realm Notifications with read state.
  - **Possible merge point with ticket 05:** the migration number (000039) and `NewRealms`' signature.
  - `docs/architecture/consistency.md`: new rows "Promote Operator" (which also describes `listAdmissions`), "Demote Operator" and "Mark Realm Notification read" (with `listRealmNotifications`).
