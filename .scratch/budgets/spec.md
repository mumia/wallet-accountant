# Spec: Budgets

Status: ready-for-agent

A Household can't yet say what it *meant* to spend or earn, so it can't compare that with what happened. This spec adds **Budgets**: a planned amount per root Income or Expense Category, monthly or yearly, compared with the actuals booked in the Ledger. It is the first of Planning's two specs. The second, Scheduled transactions + Matching + Forecasts, is independent of this one, and its decisions are kept under "Further Notes" so nothing here boxes it in. Both were decided with the user on 2026-12-01 and 2026-12-02.

This spec covers only the backend. The last ticket writes a hand-off note for `../wallet-accountant-ui`. The contract change is **additive**.

## Problem Statement

A member can see every Transaction and its Category, but not whether the month went to plan. They can't say "Food: 1,000 a month" and see 870 spent, or "Car insurance: 1,200 a year" and see it paid. They also can't tell whether a month's numbers are complete while rows are still Uncategorised.

## Solution

- **A Budget belongs to a root Category** of kind Income or Expense (ADR-0028). Its **actual** counts every booked Transaction in the root's whole sub-tree, by Transaction date. Sub-Categories never have a Budget. Their actuals appear under their root as a breakdown.
- **Monthly or yearly.** A Category's Budget is either monthly or yearly in a given year. It can switch kind only from a January. A yearly Budget is shown only in the year view, and is never split into months.
- **A recurring amount applies from a month onward**, until a later change takes over ("Food 1,000/month from 2027-01", then "1,100 from 2027-04"). Changes can start in any month, past or future: Budgets are plans, not books, so Month close doesn't lock them. "No Budget from month X" ends one. Views always show the current plan, and the events keep its history.
- **Month overrides** set a monthly Budget's amount for a single month (December Food: 1,500). An override wins over the recurring amount, survives later changes to the recurring amount, can be 0, and stays until cleared.
- **No rollover.** Each period stands alone.
- **Moving a budgeted root** under another Category merges its Budget into its new root's Budget across its whole history (ADR-0028), later, in Planning.
- **Actuals** come only from booked Transactions. A reversal cancels its original. Transfer legs and Internal Categories never count. Pending Imported transactions don't count either. Each view shows the period's Uncategorised money in and money out, so a member knows the actuals aren't complete yet.
- **Base currency.** Budgets are in the Household's Base currency. Transactions in other currencies are left out until foreign-currency rows exist, and each view says how much was left out, per currency.
- **Views:** a month view and a year view, each with Income and Expense trees, planned, actual and remaining per root, unbudgeted roots that had activity, and totals.

## User Stories

1. As a member, I want to give Food a monthly amount, so that I can see each month whether we kept to it.
2. As a member, I want to give Car insurance a yearly amount, so that a payment made once a year doesn't make one month look overspent.
3. As a member, I want to budget only top-level Categories, so that I'm never forced to spread an amount across sub-Categories.
4. As a member, I want a Budget's actual to include every sub-Category, so that Groceries and Eating out count toward Food.
5. As a member, I want to change a monthly amount from a given month on, so that a raise or a new rent doesn't rewrite earlier months.
6. As a member, I want to correct a past month's plan, so that a plan I set late still covers the months it was meant for.
7. As a member, I want to set a different amount for a single month, so that December or a holiday month doesn't need its own Budget.
8. As a member, I want to stop a Budget from a month on, so that a Category I no longer plan for stops showing a plan.
9. As a member, I want a month view with planned, actual and remaining per Category, split into Income and Expense, so that I see the month at a glance.
10. As a member, I want a year view that adds up the monthly and yearly Budgets, so that I see the year at a glance.
11. As a member, I want to see Categories with activity but no Budget, so that unplanned spending isn't hidden.
12. As a member, I want to see how much is still Uncategorised in the period, so that I know whether the actuals are final.
13. As a member, I want to see how much was left out because it was in another currency, so that the actuals never mislead me silently.
14. As a member, I want a moved Category's Budget to join its new top-level Category's Budget, so that tidying my Categories never loses a plan or counts money twice.
15. As a member, I want sub-Category breakdowns under each Budget, so that I see where an overspend came from.

## Implementation Decisions

### Periods and plans (one domain module)

- **Period** values: a month (`YYYY-MM`) and a year (`YYYY`).
- **A plan** is a pure value per Category: an ordered list of **changes** (from a month: kind `MONTHLY` or `YEARLY` with an amount, or none) plus a set of **month overrides**. These functions are table-tested:
  - **`PlannedFor(month)`**: the override if there is one, otherwise the recurring amount, when the Category is monthly in that month; otherwise none.
  - **`PlannedFor(year)`**: the yearly amount when the Category is yearly that year, the sum of its twelve months' `PlannedFor` when it's monthly, otherwise none. A year can't mix the two kinds, because a switch only happens from a January.
  - **`Merge(root, moved)`**: as in ADR-0028. Year by year, the moved plan is converted into the root's kind for that year: monthly into yearly by adding up its twelve months, yearly into monthly by dividing by 12 rounded down to the currency's decimals, with the remainder added to December as an override. The two plans are then added up per period. Periods where neither side had a Budget stay empty. Overrides survive only where they're needed to express the sum. If the root had no Budget, the moved plan carries over unchanged. The result is a normal plan, built from the union of both plans' change months.
- **Validation** (422 `/problems/invalid-budget` with a `reason`):
  - The Category must be a root (`NOT_A_ROOT_CATEGORY`), the Household's (422 `/problems/invalid-category`), and not Internal (422 `/problems/internal-category`).
  - The amount must be ≥ 0 (`NEGATIVE_AMOUNT`), in the Base currency, with no more than its decimal places (`INVALID_AMOUNT`).
  - A change that is `YEARLY`, or that switches kind, must start in a January (`NOT_FROM_JANUARY`).
  - An override needs the Category to be monthly that month (`NOT_MONTHLY`).
- **Switching to yearly** from year Y drops the month overrides from Y onward. **Ending** a Budget from month X drops the overrides from X onward. The response lists the overrides it dropped. **A change** replaces the plan from its month until the next later change, which stays. The same change again records nothing.

### Budget aggregate

- **`Budget`**, event-sourced in Planning (ADR-0011), has one stream per root Category, keyed by the Category's ID. Its events:
  - `budget.changed` (from month, kind, amount or none, and the overrides it dropped);
  - `budget.overrideset`, `budget.overridecleared`;
  - `budget.merged` on the root, carrying the moved Category's ID and the resulting plan;
  - `budget.mergedaway` on the moved Category, leaving it with an empty plan.
- **Who:** any member (ADR-0003). Every command checks the Category through a Ledger query port (it's a root, the Household's, its kind) and reads the Base currency through a Households query port.
- **Read model:** `budgets` (household, category, plan as JSON) and a stored fold, with RLS (ADR-0014).

### Actuals (deferred)

- **A new forwarding handler, `planning.budget-actuals`**, listed in `wiring.handlers()`, reacts to the Ledger's Transaction events (ADR-0013). Nothing consumes Ledger events today, so the new consumer group replays the full history on first start, and no backfill is needed.
  - **`transaction.recorded`:** one row per Posting on a Category in `budget_actual_postings`: transaction, Category, Transaction-date month, currency, and the amount as the Account sees it (positive is money in). Transfer legs and Opening balances post to Internal Categories. They're stored too, so the Uncategorised note works, but they never count toward a Budget. A reversal is just another recorded Transaction with the opposite Postings, so it cancels its original in the same month.
  - **`transaction.categoryset`:** the Transaction's rows move from the previous Category to the new one.
- **Read time:** rows are summed per Category and month, with the Category tree read through the Ledger query port, and rolled up to each root. So a moved Category's history counts under its new root in every period (Q11). An Expense actual is money out shown as a positive amount. An Income actual is money in.
- Rows in a currency other than the Base currency are summed separately as **not converted**.

### Merge on move (deferred)

- **A forwarding handler, `planning.budget-merge`**, on the Ledger's `category.moved` event, when the moved Category has a non-empty Budget and its new parent isn't the root level:
  1. Find the new root of the parent named in the event, through the Ledger query port, as it stands now.
  2. In one database transaction, record `budget.merged` on that root's stream with `Merge(rootPlan, movedPlan)` and `budget.mergedaway` on the moved Category's stream, in Category ID order.
- The Ledger's move command doesn't change, and is never refused because of Budgets.

### Views

- **Month view**, `GET /households/{household_id}/budget-months/{month}`:
  - `{ month, currency, income, expense, planned_net, actual_net, uncategorised: { money_in, money_out }, not_converted: [{ currency, money_in, money_out }] }`.
  - `income` and `expense` are each `{ planned_total, actual_total, categories }`. `categories` holds the roots that have a Budget or activity in the month, by name. Each root is:
    - `{ category_id, name, period: MONTHLY | YEARLY | null, planned?, overridden, actual, remaining?, children }`;
    - a yearly root shows its actual with no `planned` (Q3);
    - `children` is the sub-tree with `{ category_id, name, actual, children }`, leaving out branches with no activity.
  - `planned_net` and `actual_net` count monthly plans only.
- **Year view**, `GET …/budget-years/{year}`: the same shape. `planned` is `PlannedFor(year)` for monthly and yearly roots alike, and `actual` covers the year so far.
- **Plans:** `GET …/budgets` (cursor-paginated, by Category name) and `GET …/budgets/{category_id}` (404 for a Category that isn't the Household's; an unbudgeted root gives an empty plan) return `{ category_id, changes: [{ from_month, period, amount? }], overrides: [{ month, amount }] }`.

### Contract

Every addition below goes into `api/openapi.yaml` in the ticket that builds it. None of them may change shape without a comment on this spec. Amounts use the existing `Money` schema.

- `changeBudget`: `POST …/budgets/{category_id}/changes` with `{ from_month, period, amount? }`. Leaving out `amount` ends the Budget. Returns 200 with `{ budget, dropped_overrides }`.
- `setBudgetOverride`: `PUT …/budgets/{category_id}/overrides/{month}` with `{ amount }`. Returns 200 with the Budget.
- `clearBudgetOverride`: `DELETE …/budgets/{category_id}/overrides/{month}`. Returns 204. Clearing a month with no override is also 204.
- `listBudgets`, `getBudget`, `getBudgetMonth` and `getBudgetYear`, as under "Views".
- **Writes** take an Idempotency-Key, as other commands do.
- **New problem type:** `invalid-budget`, with `reason` one of `NOT_A_ROOT_CATEGORY`, `NEGATIVE_AMOUNT`, `INVALID_AMOUNT`, `NOT_FROM_JANUARY` or `NOT_MONTHLY`.
- **Version:** additive only. The merge commit of ticket 04 is tagged **`v0.14.0`**.

### Database

New migrations after `000032_rule_applications`, each table with RLS like every other (ADR-0014):
- the `Budget` folds and the `budgets` read model;
- `budget_actual_postings`, indexed on `(household_id, month)` and on `transaction_id`.

### Documentation

Ticket 05:
- **`internal/planning/CONTEXT.md`:**
  - **Budget** reshaped: root Categories only, monthly or yearly, a recurring amount from a month, overrides;
  - new entries **Recurring amount** (`_Avoid_: default, base amount`) and **Month override** (`_Avoid_: exception, adjustment`);
  - "sub-Category also counts toward the Budgets of every Category above it" becomes "counts toward its root's Budget".
- **`docs/architecture/consistency.md`:**
  - rows for Change Budget, Set and Clear override;
  - Move Category's deferred effect: the Budget merge;
  - check the existing "Budget actuals" mentions against the handler.
- **`CONTEXT-MAP.md`:**
  - Ledger → Planning names `category.moved` and the Transaction events;
  - Planning reads the Category tree through a Ledger query, and the Base currency through Households.
- **ADR-0028** (written during the grilling): read it again against the final code, and amend it only if the code shows it's wrong.

### Delivery

- **Tickets:**
  - 01: actuals handler, monthly Budgets (change, end), `listBudgets`, `getBudget`, and the month view;
  - 02: yearly Budgets, switching kind from January, and the year view;
  - 03: month overrides;
  - 04: merge on move, tagged `v0.14.0`;
  - 05: glossary, consistency and context-map updates;
  - 06: UI hand-off note.
- **Order:** 01 → 02 → 03 → 04 → 05. 06 after 04.

## Testing Decisions

- **What a good test checks:** behaviour through the public interface:
  - domain table tests for plans and merging;
  - Decider tests for `Budget` (`decidertest`);
  - handler tests feeding events;
  - HTTP integration tests (`apitest`, testcontainers PostgreSQL), with ogen validating every response against the contract.
- **Plans:**
  - a change from April keeps a later change from July;
  - an end from X with a resumption later;
  - an override wins and survives a change;
  - a switch to yearly drops overrides from that January;
  - `PlannedFor(year)` of a monthly plan with an override;
  - a kind switch outside January is refused.
- **Merge:**
  - monthly + monthly;
  - monthly into a yearly root (the twelve real months added up, overrides included);
  - yearly into a monthly root (÷ 12, remainder in December, added to an existing December override);
  - into a root with no Budget (carried over unchanged);
  - periods where only one side had a Budget;
  - empty + empty stays empty.
- **Actuals (HTTP, after the worker catches up):**
  - an Accept and a cash Transaction count in their Transaction-date month;
  - a reversal cancels its original;
  - a Transfer leg never counts;
  - `changeTransaction` and a Rule apply move the actual between roots;
  - a sub-Category counts under its root;
  - a Category move shows past actuals under the new root;
  - Uncategorised is shown in its note;
  - an Account in another currency is left out and shown in `not_converted`.
- **Budgets (HTTP):** every `invalid-budget` reason, the internal and foreign Categories, a sub-Category refused, another Household's Category (404), and the overrides dropped on an end or a switch.
- **Views:** a yearly root in the month view has no `planned`; the year view adds up monthly and yearly; roots with neither a Budget nor activity are left out.
- **Merge (HTTP):** moving a budgeted root under another Category's sub-Category merges into that Category, the root. The moved Category's plan is empty afterwards. Moving it back out leaves it unbudgeted.
- **Prior art:** `notifications_integration_test.go` for a forwarding handler tested end to end, and the Rule and Rule application Decider tests.

## Out of Scope

- **Spec B:** Scheduled transactions, Matching occurrences, Forecasts (see "Further Notes").
- **Budgets on sub-Categories**, rollover and envelopes.
- **Refund Categories that offset an Expense Budget**: a later candidate. Refunds stay Income (ADR-0004).
- **Over-budget alerts**, and "scheduled vs budgeted" hints.
- **Converting foreign-currency Transactions**, and what a change of Base currency does to Budgets: both wait for the foreign-currency feature (ADR-0002). The Base currency can't change today.
- **Category totals** as a separate projection.
- **The UI.** Ticket 06 writes the hand-off note.

## Further Notes

- **Decided in the grilling on 2026-12-01 and 2026-12-02:**
  - two specs, Budgets first (Q1);
  - recurring amounts from a month, plus month overrides, both in this spec (Q2);
  - one period kind per Category at a time, and yearly never split into months (Q3);
  - no rollover (Q4);
  - refunds stay Income (Q5);
  - booked actuals only, with an Uncategorised note (Q6);
  - Base currency only, with a not-converted note (Q7);
  - actuals under the current tree everywhere, stored per leaf and rolled up when read (Q11);
  - changes in any month, past ones included, not locked by Month close (Q12);
  - overrides only for monthly Budgets, 0 allowed, and surviving changes (Q13);
  - a kind switch only from a January, dropping later overrides (Q14);
  - the views as listed, with no alerts (Q15);
  - **Budgets only on root Categories** (Q22);
  - a moved root's Budget goes to the new root (Q30), merged across its whole history (Q31), converted into the root's kind (Q32), adding up what each side would have planned, with no memory afterwards (Q33);
  - merged in a deferred handler, never refusing the move (Q34);
  - recorded in ADR-0028.
- **Decided while writing this spec**, not discussed separately; challenge them in a comment:
  - monthly → yearly adds up the twelve real months, overrides included, instead of "× 12" (still Q32's intent, and it's exact);
  - ending a Budget drops its overrides from that month on, as a switch to yearly does;
  - the Budget stream is keyed by the Category's ID;
  - the planned and actual nets in the month view count monthly plans only;
  - the problem type, its reasons, and the URL shapes;
  - Q10's "not allocated to sub-Categories" line is gone, because sub-Categories can't have Budgets.
- **For spec B (Scheduled transactions + Matching + Forecasts)**, decided in the same grilling:
  - **Recurrence:** one-off, every N weeks, every N months on day D (falling back to the month's last day), and yearly. A start date, plus an optional end date or number of occurrences. No shifting to business days (Q16).
  - **Amount:** an expected amount plus an optional tolerance, exact by default (Q17).
  - **Scheduled Transfers:** a counterpart Account instead of a Category, forecasting both Accounts. Loans and crypto wallets are excluded. The Category kind gets ADR-0004's direction check (Q18).
  - **Matching** is suggested, and a User confirms it, against booked Transactions only:
    - a candidate has the right direction, an amount within tolerance, a date within ±N days, and the same Category or the same Party;
    - there's a bulk "confirm all";
    - a suggested Match already takes the occurrence out of the Forecast;
    - one-to-one, but the model stays open to partial payments later (Q19, Q24).
  - **Overdue occurrences** stay in the Forecast, dated today, until Matched or Skipped (Q20).
  - **Forecast:** computed when read. A 12-month daily series per Account, plus the Household total over Base-currency Accounts, with the lowest point marked and no warnings (Q21).
  - **Changes** apply from a date onward. Single occurrences can only be Skipped. Ending one means setting an end date. Deleting is allowed only if nothing was ever Matched or Skipped (Q23).
  - **Match lifecycle:** Unmatch exists, reversing the Transaction removes the Match, and closed months are fine (Q24).
  - **UI reads:** an occurrences list (upcoming, due, overdue, with suggestions, Confirm, Skip and confirm all), and a read-only "Matches *X*" badge on Transactions (Q25).
  - **The Forecast starts from the booked balance**, with a note on the pending rows it doesn't include (Q26).
  - **The missing-payment Notification:** one per overdue occurrence, raised after N days (per Scheduled transaction, default 5, the same N as the matching window), unread for every member (Q8, Q27).
  - **Independent of Budgets** (Q28).
  - **One spec** (Q29).
  - **New glossary terms:** Occurrence, Skipped, Scheduled Transfer.
  - **Later candidates:** the Budget remainder in the Household Forecast (Q9), changing a single occurrence, and partial payments.

## Comments

### 2026-12-02, ticket 01

- **The Budget stream can't be keyed by the Category's raw ID.** The event store's `UNIQUE (subject, streamversion)` spans every stream type, and the Category's own `ledger.category` stream already has that ID, so the first `budget.changed` collided with it. The Budget stream's ID is now a name-based UUID (v5) of the Category's ID (`app.BudgetStreamID`): still one stream per root Category, found from its ID, never colliding. `budget.changed` carries `categoryid`, so the fold (and a rebuild) knows its Category, and the `budgets` table is keyed by `stream_id` with a unique `category_id`. Ticket 04's `budget.merged` and `budget.mergedaway` go to the streams derived from the root's and the moved Category's IDs.
- **Read this way while building it**; challenge any of them here:
  - **`actual_net`** leaves yearly roots out, as `planned_net` does, and counts unbudgeted roots (their money is real). In ticket 01 it is simply income actuals less expense actuals.
  - **`not_converted`** adds up Income, Expense and Uncategorised rows in other currencies. Transfer legs and Opening balances are left out there too.
  - **Money in and out** (`uncategorised`, `not_converted`) net each Transaction with its reversal first, so a reversed row is neither money in nor out. Each `budget_actual_postings` row keeps `original_transaction_id` for that. A Category's actual is the plain sum, which comes to the same.
  - **"Activity"**, which puts an unbudgeted root or a sub-Category in a view, means some Transaction in its sub-tree didn't net to zero with its reversal.
  - **A `YEARLY` change, and an unknown `period`, are 400** until ticket 02. The contract already lists `YEARLY` and every `invalid-budget` reason, so ticket 02 changes no shape.

### 2026-12-02, ticket 02

- **Read this way while building it**; challenge any of them here:
  - **`NOT_FROM_JANUARY`** is checked on the plan the change leaves, not just the change itself. So ending a yearly Budget (with either period) must also be from a January, and a change from a January is refused when it would leave a later change switching period mid-year (e.g. `YEARLY` from 2027-01 over a plan that has a `MONTHLY` change from 2027-07). That's what keeps a year from mixing the two kinds.
  - **The year view's nets** (`planned_net`, `actual_net`) count monthly and yearly roots alike: the month view leaves yearly roots out only because a month never plans them.
  - **The year view's `period`** is the period of the Budget in force in any month of the year (a year never has both). A monthly Budget that starts or ends mid-year is `MONTHLY`, and its `planned` adds up only the months it covers.
  - **"`actual` covers the year so far"** is every booked row dated in the year, with no cut-off at today. A cash Transaction can't be dated after today and statements report the past, so in practice that is the year so far.
  - **`BudgetYear.year`** is an integer (`2027`), and the path parameter is written YYYY.
  - **`overridden` in the year view** is always false for now. Ticket 03 should decide whether it means "some month of the year has an override".

### 2026-12-02, ticket 03

- **Read this way while building it**; challenge any of them here:
  - **Which overrides a change drops:** those it leaves in a month without a monthly Budget. With no later change that's the spec's "from Y on" / "from X on" exactly. When a later monthly change resumes the Budget (an end from 2027-05 with a resumption from 2027-09), the overrides from the resumption on stay: the change only replaces the plan until the next later change, so it leaves those months alone. Overrides never come back when a Budget resumes.
  - **`overridden` in the year view** is true when some month's plan in the year is an override (`planned` then includes it).
  - **`setBudgetOverride` (`PUT`) takes no Idempotency-Key:** the middleware only honours one on POST, PATCH and DELETE, as `saveCsvMapping` (the other `PUT`) shows, and setting the same amount again records nothing anyway. `clearBudgetOverride` takes one.
  - **`clearBudgetOverride` on a Category that isn't the Household's** is 422 `/problems/invalid-category`, as `changeBudget` and `setBudgetOverride` answer. An Internal Category or a sub-Category never has an override, so clearing one is 204.

### 2026-12-02, ticket 04

- **The December remainder has a horizon** (decided with the user). A yearly Budget with no end, merged into a monthly root, would need its December remainder override every year from then on, and a plan holds only so many overrides. So `Merge` gives December its remainder up to the later of the last year either plan names (in a change or an override) and the year of the move. After that, December plans the rounded-down amount like every other month, so a year is short by less than 12 of the currency's smallest units. That also keeps stale overrides out of far-future Decembers, which would otherwise survive the member's next change to the amount.
- **Read this way while building it**; challenge any of them here:
  - **"Year by year in the root's kind":** in a year the root has no Budget, the moved plan keeps its own period. So a root with a Budget only from 2027 takes a moved yearly 2026 as yearly 2026.
  - **The merged plan** has a change only where the added-up recurring amount changes, and an override only in a month whose added-up plan differs from it. An override from either side that the sum no longer needs (one equal to the recurring amount) doesn't survive.
  - **A parent whose root is now the moved Category** (it was moved out and the parent's branch moved under it since) merges nothing.
