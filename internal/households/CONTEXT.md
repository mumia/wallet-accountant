# Households

Who uses Wallet Accountant and what they share. A Realm is the tenant: an independent space no other Realm can see into (ADR-0030). Inside it, a Household is the only ownership and privacy boundary (ADR-0003).

## Language

**Realm**:
A completely independent space on the instance, for one family or a group of families, holding its own Households and Admissions. Nobody in one Realm can see, list, admit or refer to anyone or anything in another. It is created by the operator with the `bootstrap` run mode, and named by its first Operator (ADR-0030).
_Avoid_: Tenant, family, workspace, organisation

**User**:
A person who uses Wallet Accountant, known to others by a display name they choose, the same in every Realm. A User exists only after redeeming an Invitation, is admitted to any number of Realms and belongs to any number of Households in them.
_Avoid_: Customer, member account

**Admission**:
The fact that a User is let into a Realm. It is granted by redeeming any Invitation to that Realm or to one of its Households, and an Operator can revoke it, which also removes the User from every Household of theirs in that Realm.
_Avoid_: Registration, access, membership (that's a Household's)

**Operator**:
An admitted User who controls who is admitted to their Realm. It grants no access to any Household's data. Operators are equal, and a Realm always has at least one.
_Avoid_: Admin, Instance administrator, owner, superuser

**Invitation**:
A single-use code that expires after 24 hours and admits one person to a Realm, and possibly to one of its Households or to the Operator role, when they redeem it after signing in. The **bootstrap Invitation** makes a new Realm's first Operator and the **recovery Invitation** makes another Operator; both are issued by the operator with the `bootstrap` run mode (ADR-0017, ADR-0030). An Invitation **to the Realm** is issued by an Operator. An Invitation **to a Household** is issued by a Member and admits to its Realm too (ADR-0025).
_Avoid_: Sign-up link, registration token

**Claim**:
What creating an account from an Invitation does to it: the Invitation is reserved for the new identity, so only that identity can redeem it after signing in, without needing the code again. A claim doesn't extend the expiry or stop a revocation (ADR-0031).
_Avoid_: Reservation, acceptance

**Unregistered**:
Someone the OIDC provider has authenticated who has no Admission in any Realm, because they never redeemed an Invitation or have been removed from every Realm. They can see their registration status and redeem an Invitation, nothing else.
_Avoid_: Pending user, guest

**Household**:
A group of Members in one Realm who share all of its Accounts, Categories and Budgets. It belongs to its Realm for life and always has at least one Member. Everything in a Household is visible to all its Members; money that should stay private belongs in a separate Household.
_Avoid_: Family, group, team

**Member**:
An admitted User who belongs to a Household. Every Member is equal and sees everything in it.
_Avoid_: Participant, owner

**Notification**:
Something its readers should know about, either in a Household, shown to its Members, or in a Realm, shown to its Operators.
_Avoid_: Alert, message
