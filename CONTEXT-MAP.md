# Context Map

Wallet Accountant tracks where a Household's money goes and how that compares to what it planned. It is one Go binary made of four bounded contexts plus a shared kernel (see ADR-0009).

## Contexts

- [Shared kernel](./internal/sharedkernel/CONTEXT.md): currency and exchange-rate language, and Match, which every context uses
- [Households](./internal/households/CONTEXT.md): Users, their admission through Invitations, Households and membership; the ownership and privacy boundary
- [Ledger](./internal/ledger/CONTEXT.md): Accounts, Categories, Transactions and Postings; Transfers and their Matches; balances and Month close
- [Ingestion](./internal/ingestion/CONTEXT.md): getting transactions in from Connections, categorising them with Rules, and Matching or Accepting them
- [Planning](./internal/planning/CONTEXT.md): Budgets, Scheduled transactions and Forecasts

## Relationships

- **Households → all contexts**: every other context references Households and Users by ID only. Everything is scoped to one Household.
- **Ingestion → Ledger (immediate)**: Accepting or Matching an Imported transaction creates or confirms a Ledger Transaction in the same database transaction. Accepting it as a Transfer to a cash Account books it as a Transfer leg, records or Matches the cash leg, and confirms their Match, all in the Ledger in the same database transaction. Accepting it as a Transfer to a bank or credit card Account books only its own leg, In transit or Matched to that Account's In transit leg; Accepted together with a pending row on that Account, it books both rows' legs and confirms their Match. The suggested In transit legs are read through a Ledger query. The Ledger owns transfer Matches. An Account's first Statement import records its Opening balance in the same way, and voiding that import reverses it. Every import, Keep, Discard and Void reads the Account's Open month first, to ignore rows in closed months and to refuse changes outside the Open month (ADR-0024). A Rule application, and its undo, recategorise each Accepted Transaction through the Ledger, with the Ledger's own Category checks (a closed month's Transaction can change Category, but never to Uncategorised), and record the Category source in Ingestion, in the same database transaction (ADR-0027). Rules, Category suggestions and previews read the Household's Categories, their names and kinds, through a Ledger query. Ingestion references Accounts and Categories (in Rules) by ID.
- **Ledger → Ingestion (immediate)**: before a Month close, Ledger asks Ingestion whether every Imported transaction for that Account and month is Matched or Accepted, and whether every relevant Balance check passed. Reversing an Accepted Transaction returns its Imported transaction to pending, clearing its Category and Category source, in the same database transaction. Changing the Category of a Transaction Accepted from an Imported transaction (`changeTransaction`) records the new Category on the Imported transaction and marks its Category source Manual, in the same database transaction, so no Rule application overwrites it (ADR-0027). The Ledger never refers to a Rule.
- **Ledger → Planning (deferred)**: the Ledger's `transaction.recorded` and `transaction.categoryset` events update Budget actuals (`planning.budget-actuals`), and its `category.moved` event merges a moved root's Budget into its new root's (`planning.budget-merge`, ADR-0028). Ledger events will also update Forecasts and trigger Match suggestions for Scheduled transaction occurrences. Planning references Accounts and Categories by ID. The Ledger never refers to a Budget, and never refuses a move because of one.
- **Planning ← Ledger, Households (immediate)**: Budget commands, the Budget merge and the Budget views read the Household's Category tree (parents, names, kinds, Internal Categories) through a Ledger query, so actuals always roll up under the current tree, and the Base currency through a Households query.

What happens immediately and what happens later, command by command, is listed in [docs/architecture/consistency.md](./docs/architecture/consistency.md).
