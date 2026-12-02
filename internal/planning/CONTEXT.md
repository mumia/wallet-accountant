# Planning

What a Household expects to earn and spend, and how its Accounts' balances will develop.

## Language

**Budget**:
The plan for one root Income or Expense Category, compared against what actually happened. In any year it is either monthly or yearly, and it can switch only from a January. It is made of Recurring amounts, each from a month on, and, while monthly, Month overrides. A yearly Budget is shown only in the year view and never split into months. Sub-Categories never have a Budget: activity in a sub-Category counts toward its root's Budget. Moving a budgeted root under another Category merges its Budget into its new root's, across its whole history (ADR-0028). Budgets are plans, not books, so Month close doesn't lock them, and each period stands alone, with no rollover.
_Avoid_: Envelope, limit, goal, income plan

**Recurring amount**:
What a Budget plans per month, or per year, from a given month on, until a later change takes over: "Food 1,000 a month from 2027-01", then "1,100 from 2027-04". A change can start in any month, past or future. A change with no amount ends the Budget from that month.
_Avoid_: Default, base amount

**Month override**:
The amount a monthly Budget plans for one single month instead of its Recurring amount, such as December's Food at 1,500. It can be 0, survives later changes to the Recurring amount, and stays until it is cleared, or until a change leaves its month without a monthly Budget.
_Avoid_: Exception, adjustment

**Scheduled transaction**:
A template for money expected on known dates, such as a monthly salary or yearly insurance, with an Account, a Category, an expected amount and a recurrence. Its occurrences feed Forecasts and are Matched to the real transactions when they arrive.
_Avoid_: Recurring payment, standing order, forecast entry

**Forecast**:
The projected future balance of an Account, built from its current balance and its upcoming Scheduled transactions.
_Avoid_: Projection, prediction, cash-flow plan
