# The Category source is kept in Ingestion, on the Imported transaction

Every Transaction Accepted from an Imported transaction, other than a Transfer leg, records where its Category came from: the **Rule** or Rules that suggested it, a **Learned** suggestion, or **Manual** (any other Category, or any later recategorisation by a User). In Uncategorised it has no source. A retroactive Rule apply overwrites Transactions whose source is a Rule or Learned, or that have none. It never overwrites a Manual one.

- **The source lives on the Imported transaction, in Ingestion.** Rules are Ingestion's, so the Ledger never refers to a Rule.
- **The Ledger's recategorise command marks the source Manual in the same database transaction**, through Ingestion. This is the same immediate call a Reversal already makes to return its Imported transaction to pending (ADR-0013).
- **A retroactive apply and its undo recategorise Ledger Transactions through the Ledger**, and set the source in the same database transaction. The Ledger's rules for Categories still hold, including the closed-month rule of ADR-0024: a closed month's Category can change, but never to Uncategorised.

We chose this because a Rule only means something in Ingestion: it matches on Party and the bank's description, which come from statements. Putting the source on the Ledger Transaction would make the Ledger refer to Rule IDs and know about suggestions. It would also give the dependency between the two contexts a second direction, for a concept the Ledger never acts on.

## Consequences

- A Transaction entered by hand has no Category source. Rules don't reach it until Rules cover manual entry.
- Every Ledger command that changes the Category of a Transaction from an Imported transaction must update the source in the same database transaction. A new such command that forgets to would let a later retroactive apply overwrite a User's choice.
- Reading "why does this Transaction have this Category" means joining the Ledger Transaction to its Imported transaction.
