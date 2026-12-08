# The Realm is the tenant: independent spaces above the Household

One instance can now serve several families who each manage their Households completely independently. A **Realm** is that independent space, and it replaces the Household as the tenant boundary of ADR-0005. Every Household belongs to exactly one Realm for its whole life. Nobody in one Realm can see, list, admit or refer to anyone or anything in another. ADR-0003 still holds inside a Realm: the Household remains the only ownership and privacy boundary between Members.

The instance is still self-hosted (ADR-0005). It is shared by families who trust whoever runs the deployment, but the isolation is built to the standard a hosted service would need. This amends ADR-0005, ADR-0014, ADR-0017 and ADR-0025. All existing data is reset, so there is no migration from the single-tenant model.

## Identity is instance-wide, admission is per Realm

A person has one User for their OIDC identity (ADR-0010), whichever Realms they use. Being let into a Realm is a separate fact, an **Admission**, one per Realm and User. A User with no Admission in any Realm is **Unregistered**: they can see their status and redeem an Invitation, nothing else. A User removed from every Realm keeps their User and can be admitted again; deleting it would be erasure, which waits for a hosted service.

The display name belongs to the User and is the same in every Realm.

**Instance administrator is removed.** There is no role above a Realm. Whoever has deployment access can list Realms through a read-only run mode, and that is all the instance offers above a Realm.

## Operators

An **Operator** controls who is admitted to their Realm. Like the Instance administrator before (ADR-0017), it grants no access to any Household's data: an Operator sees a Household only by being a Member of it.

- Operators are equal. Any Operator can promote an admitted User to Operator and demote any other Operator.
- A Realm always has at least one Operator, so the last one can't step down.
- Any Operator can rename the Realm, issue and revoke Realm invitations, and revoke Admissions.
- Every promotion and demotion raises a Realm Notification for every Operator.

## Creating a Realm: bootstrap per Realm

ADR-0017's reasoning stands: access to the deployment is the proof of authority. The `bootstrap` run mode now works per Realm:

- `bootstrap` with no Realm creates a Realm with a new UUID and no name, issues its **bootstrap Invitation**, and prints the Realm ID and the code. Nobody is admitted to a Realm that has no name yet, so nobody can see it.
- Whoever redeems the bootstrap Invitation becomes the Realm's first Operator and names the Realm on the register screen, next to their own display name if they are new to the instance.
- `bootstrap --realm <id>` before that redemption reissues the code, as ADR-0017 described, so only one bootstrap code per Realm is ever valid.
- `bootstrap --realm <id>` once the Realm has an Operator issues a **recovery Invitation**, again only one valid at a time per Realm. It covers the one way a Realm can lose control: its only Operator losing their identity. Redeeming it admits the redeemer if needed and promotes them to Operator. It never demotes anyone: the new Operator decides, and every Operator is notified.

Bootstrap and recovery Invitations have no actor and record `issuedby: operator`, as ADR-0017 does. Their codes are printed with `fmt` and expire 24 hours after they are issued.

## Invitations

Everything is still one Invitation concept (ADR-0025). Redeeming any Invitation creates the User if the identity has none, and grants the Admission if the User has none in that Realm.

| Invitation | Issued by | Redeeming it |
|---|---|---|
| Bootstrap | the operator, through `bootstrap` | admits to the Realm and makes the first Operator, who names the Realm |
| Recovery | the operator, through `bootstrap --realm` | admits to the Realm if needed and promotes to Operator |
| To a Household (ADR-0025) | any Member of that Household | admits to the Realm and makes the redeemer a Member of the Household, in one step |
| To the Realm | Operators only | admits to the Realm only. The User can then create their own Household or join others |

Any Member can still admit people to their Realm through a Household Invitation, as ADR-0025 decided. That delegation now stops at the Realm boundary. A Realm invitation is the way a new family joins a Realm without first being invited into somebody else's Household. Realm and Household Invitations expire after 24 hours, are never reissued and can be revoked: Realm invitations by any Operator, Household Invitations by any Member.

The **code lookup** stays in instance scope, because whoever redeems a code doesn't know its Realm yet.

Someone with no identity yet doesn't have to get one first. From any of these Invitations they can **create an account**, which claims the Invitation for the new identity, and then sign in and redeem it (ADR-0031). That includes the bootstrap Invitation, so a new Realm's first Operator needs nothing made for them in the IdP.

## Inside a Realm

- Any admitted User can create a Household in that Realm.
- A Household transfer only links Households in the same Realm. Money moving to a Household in another Realm is booked by each side separately, as with anyone outside the instance.
- **Revoking an Admission** removes the User from every Household they belong to in that Realm, immediately, in one database transaction (ADR-0013). The command revokes the Admission, then sets each of the User's Households in turn and removes the Member. It is refused as a whole if the User is the last Member of any of them, and it is refused for an Operator, who must be demoted first. Each Household's Members get the usual removal Notification. The removed User gets none, since they can no longer see anything in the Realm.
- Notifications are either Household-scope, as today, or **Realm-scope**: they have a Realm and no Household, and are shown to that Realm's Operators.

## The Realm in requests

The access token carries identity only. We rejected putting the Realm in the JWT: the provider is a shared platform IdP (ADR-0022) that any OIDC provider can replace (ADR-0010), Admissions are the app's own data (ADR-0017), and a User in two Realms would need a new token to switch.

The Realm is in the path: `/api/realms/{realmId}/…`, with Households under it at `/api/realms/{realmId}/households/{householdId}/…`. The middleware resolves the caller's User in instance scope and checks their Admission to the Realm. When the path names a Household, it also checks that the Household belongs to that Realm and that the caller is a Member. A Realm the caller isn't admitted to, or a Household in another Realm, gets the same 404 as one that doesn't exist.

## Isolation: three nested scopes

This amends ADR-0014. Every table and every event carries a `realm_id`, except three things that by nature belong to no Realm:

- Users and their identity lookup (OIDC issuer and subject → User);
- the Invitation code lookup;
- the Realm registry.

They stay in **instance scope**, and their events carry neither `realmid` nor `householdid`. Every other event carries a `realmid` CloudEvents attribute (ADR-0015), and Household events also carry `householdid`. Every Household-scoped table has `realm_id` and `household_id`, with a composite foreign key `(realm_id, household_id)` → `households (realm_id, id)`, so a row can never point at a Household in another Realm.

Row-level security reads two transaction-local settings, `app.realm_id` and `app.household_id`, each through `NULLIF(current_setting(…, true), '')::uuid` as ADR-0014 describes. The scopes nest:

| Scope | Settings | Visible and writable |
|---|---|---|
| Instance | neither set | instance-level rows only |
| Realm | `app.realm_id` set | rows of that Realm with no Household: the Realm, Admissions, Operators, Realm invitations, Realm Notifications, the Realm's list of Households |
| Household | both set | that Household's rows, **and** the Realm rows of its Realm |

Realm rows stay visible in Household scope, because a Household request needs Realm facts such as the caller's Admission. Household rows need both settings to match. Instance rows are visible only when neither is set, as before.

Event handlers and `rebuild` set both settings from an event's `realmid` and `householdid`, and leave both empty for an event with neither. Time-driven sweeps (ADR-0029) list Realms in instance scope, then the Realm's Households in Realm scope, then do their work in each Household's scope. A command that spans scopes writes its instance-level events first, then sets the Realm, then the Household, within one transaction, as ADR-0017 foresaw.

## Aggregates

Each is a Decider with a stored fold (ADR-0011).

| Aggregate | Events (`io.walletaccountant.households.<aggregate>.<event>.v1`) |
|---|---|
| Realm | `realm.created` (by `bootstrap`, no actor), `realm.named`, `realm.renamed`, `realm.operatorpromoted`, `realm.operatordemoted` |
| Admission, one per Realm and User | `admission.granted`, `admission.revoked` |

The Realm holds its whole set of Operators, so it alone enforces "at least one Operator". Admissions are separate streams, so concurrent redemptions don't contend on the Realm. Promoting checks the User's Admission. Revoking an Admission checks that the User isn't an Operator.

## Considered Options

- **Keep the Household as the tenant** and give each family its own instance. Rejected: one deployment, IdP project and database per family is far more to run than a column and a policy.
- **Users belong to one Realm**, with a separate User per Realm. Rejected: a person in two families would have two identities in the app for one OIDC subject, and the identity lookup would no longer be unique.
- **Users stay instance-wide and the Realm only groups Households.** Rejected: whoever admits someone would admit them to every Realm, so families wouldn't be independent.
- **The Realm in the JWT.** Rejected, as explained above.
- **The Household implies the Realm**, with no Realm in the path. Rejected: the Realm should be explicit in every request, as it is in every row.
- **`realm_id` only on Realm tables**, with Household tables isolated by `household_id` alone. Rejected: we want every row to say which Realm it belongs to, and every policy to check it.
- **Self-service Realm creation** or an instance-level role that creates Realms. Rejected for the reasons ADR-0017 rejected first come, first served. Access to the deployment stays the proof of authority.
- **Refusing `bootstrap` once a Realm has an Operator**, as ADR-0017 did for the instance. Rejected: a Realm whose only Operator lost their identity could then never admit anyone again.
- **Realm invitations only**, so only Operators could admit anyone. Rejected: someone new would need two codes from two different people to join the books they were invited to share, which ADR-0025 already rejected.

## Consequences

- Everything above the Household is new: a second row-level security setting, a `realm_id` on every table and event, Realm-prefixed API paths, and Realm-scope Notifications.
- The migrations and all existing data are reset.
- Any Member can still let a stranger into their Realm, though no longer into anyone else's. A hosted service should still revisit that (ADR-0025).
- Recovering a Realm needs its ID, so whoever runs the deployment should keep a record of the Realm IDs `bootstrap` prints. The read-only run mode lists them.
- Personal data is unchanged: display names and OIDC subjects are still in the permanent event store, and erasure must still be settled before a hosted service (ADR-0017).
