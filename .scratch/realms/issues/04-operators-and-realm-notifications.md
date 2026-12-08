# 04: Admissions list, promoting and demoting Operators, and Realm Notifications

**What to build:**
- Operators list who is admitted and promote or demote Operators.
- Notifications gain Realm scope, so every Operator hears about each change.

Spec: user stories 12–14 and 18. ADR-0030, "Operators".

**Blocked by:** 03

**Status:** ready-for-agent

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
