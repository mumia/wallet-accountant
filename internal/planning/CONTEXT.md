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
A named template for money expected on known dates on one Account, such as a monthly salary or yearly insurance. It expects either a Category or, as a Scheduled Transfer, a Counterpart Account, and may name a Party to Match on. It is made of terms, each from a date: a signed expected amount (positive is money in) with an optional tolerance, the Category or Counterpart Account, the Party and the recurrence (once, every N weeks, every N months on a day, or yearly), anchored on that date. A change gives a whole new term from a date and replaces every later one, so Occurrences before it keep their terms. It may end on a date, or after a number of Occurrences, which becomes an end date when recorded. Its name, matching window and end aren't dated. A change or an end on or before a Matched or Skipped Occurrence is refused, so the settled past never moves, and one with any Occurrence ever Matched or Skipped can't be deleted.
_Avoid_: Recurring payment, standing order, forecast entry

**Occurrence**:
One date a Scheduled transaction expects money on, identified by the Scheduled transaction and the date, with the term that produced it. Its state is worked out when read: Matched or Skipped when that is stored for it, otherwise Upcoming after today, Due from today back to the matching window (N days, 5 by default), and Overdue before that. "Today" is the UTC date. A Matched Occurrence is linked to one booked Transaction, which Matches no other Occurrence.
_Avoid_: Instance, installment

**Skipped**:
The state of an Occurrence a member said won't happen, such as a gym fee for a month the gym was closed. It leaves the Forecast and raises no missing-payment Notification. Unskipping it brings back its date-derived state, but the Scheduled transaction still counts as settled and can't be deleted.
_Avoid_: Cancelled, ignored

**Scheduled Transfer**:
A Scheduled transaction that moves money between its Account and a Counterpart Account of the Household in the same currency, instead of naming a Category, such as a monthly saving into a savings Account. Its expected amount is what its Account sees, and the Counterpart Account sees the opposite. It moves both Accounts in the Forecast and is Matched to a Transfer leg between the two. Neither Account may be a loan or a crypto wallet.
_Avoid_: Standing order, recurring transfer

**Overdue**:
The state of an Occurrence dated more than its matching window ago that is neither Matched nor Skipped. Until it is, it counts in the Forecast as if it happened today. When it has no suggested Match, the hourly sweep raises one missing-payment Notification for it, once, unless it is dated before the day its term was recorded (ADR-0029).
_Avoid_: Late, missed

**Forecast**:
Each Account's projected daily balance from today to the same day 12 months later, and the Household total: the Base-currency Accounts added up day by day, with Accounts in other currencies named as not converted. It starts from today's booked balance and adds the expected amount of every Occurrence that is neither Matched, Skipped nor suggested a Match, since a suggested one's money is already booked; Due and Overdue ones count today. It shows each series' lowest point and, per Account, its pending Imported transactions, which aren't in the balance yet. It is computed when read, never stored.
_Avoid_: Projection, prediction, cash-flow plan
