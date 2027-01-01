# 07: Clean up unused Zitadel users

**What to build:** the hourly sweep `households.unused-identities`, which deletes Zitadel users who claimed an Invitation and never set a password, and a metric and alert for those who set one but never joined. Spec: `../spec.md`. ADR-0031, "Unused identities"; ADR-0029.

**Blocked by:** 04

**Status:** ready-for-agent

- [ ] The provisioning port gains `DeleteUser(id)`. A user that is already gone counts as success, and `HasAuthMethod` can report that the user doesn't exist
- [ ] The sweep considers claims that were neither redeemed nor released, whose Invitation has expired or been revoked, whose identity has no User, and that have no `invitation.identitydeleted` yet. It covers Invitations in Realm and in Household scope
- [ ] No authentication method, 7 days after the claim: delete the Zitadel user, then record `invitation.identitydeleted`
- [ ] An authentication method, 30 days after the claim: keep the user and count them
- [ ] Already gone from Zitadel: record `invitation.identitydeleted`
- [ ] Zitadel is called outside any database transaction. One failure is reported and doesn't stop the others
- [ ] The sweep isn't registered when provisioning is off
- [ ] A gauge with the number of kept users from the last sweep, with no IDs or emails in its labels. Logs carry the Zitadel user ID, so the operator can find the user, and never the email
- [ ] Tests:
  - each row of the ADR's table, and just before 7 and 30 days;
  - an open Invitation, a redeemed one and a released claim are left alone;
  - a User who lost every Admission is left alone;
  - recording fails after the deletion, and the next run records it.
- [ ] `docs/architecture/consistency.md` lists the sweep
- [ ] `make lint` and `make test-integration` pass
- [ ] Hand-off to the deploy repo (ticket 05): a Prometheus rule that fires while the gauge is above 0, sent to ntfy about once a week instead of every 12 hours, and a runbook entry: find the user, then delete them in Zitadel or send a new Invitation

## Comments

- 2027-01-01, from ticket 02: two gaps to close here.
  - The fold keeps the claim's issuer and subject but not its time, which the 7 and 30 days need: add it, with a `FoldSchemaVersion` bump.
  - Reissuing a bootstrap or recovery Invitation ends its claim, so the fold forgets that identity and the sweep can't find it. Keep superseded claims somewhere the sweep reads, or decide to leave those to the operator.
- 2027-01-01, from ticket 04:
  - `DeleteUser` must count only 404 `COMMAND-bd4ir1mblj` as already gone. A token without rights gets a 404 too (`AUTHZ-cdgFk`), and recording `invitation.identitydeleted` for that would leave the user in Zitadel for good.
  - The chart gives the provisioner's token only to the Deployment that serves the API. With `app.runModes: [api, worker]` the sweep runs in `worker`, which then needs it as well.
