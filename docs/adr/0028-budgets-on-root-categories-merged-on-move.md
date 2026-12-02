# Budgets are set only on root Categories, and merge into the new root when one is moved

A **Budget** belongs to a root Income or Expense Category, never to a sub-Category. Its actual counts the root's whole sub-tree. A Household budgets "Food" and leaves Groceries and Eating out unbudgeted, so it never has to spread an amount over children.

The Category tree can change: a root can be moved under another Category. When a root with a Budget is moved, its Budget **merges into the Budget of its new root**:

- **Across its whole history.** For every period, the new root plans its own amount plus the amount the moved Category would have planned (its month override if it had one, otherwise its recurring amount). If neither had a Budget for a period, the period has none. The moved Category ends up with no Budget in any period.
- **Into the new root's period kind.** If the two kinds differ in a year, the moved Budget is converted into the root's kind for that year: its twelve monthly amounts are added up into a yearly one, or a yearly amount is divided by 12, with the rounding remainder in December. If the new root had no Budget at all, the moved Budget carries over unchanged.
- **It can't be undone.** Afterwards the root has one ordinary Budget, and its parts aren't remembered. A later change sets the combined amount. Moving the Category back out leaves it as a root with no Budget. The events still record the merge.
- **Planning merges later, never in the Move command.** A deferred handler in Planning reacts to the Ledger's `category.moved` event (ADR-0013). The Ledger never refuses a move because of Budgets and never refers to one.

We chose this because actuals are always read under the *current* Category tree, in every period, past ones included (they're kept per leaf Category and month and rolled up when read). If only the months after a move merged, a past month view would show a Budget on what is now a sub-Category, against actuals already counted in its new root. Merging the whole history keeps "only roots have Budgets" true in every view, and no money is counted twice.

We rejected refusing the move while a Budget exists, because the Ledger would then depend on Planning, and a User tidying Categories would have to end a Budget first. We also rejected moving the Budget to the direct new parent, which may itself be a sub-Category.

## Consequences

- Setting a Budget on a sub-Category is refused. When a sub-Category becomes a root, it has no Budget until one is set.
- The merge reads the Category tree as it stands when the handler runs. If the Category was moved again in the meantime, the merge still uses the root of the parent its event names, at that moment. *Amended (budgets ticket 04):* when that root is now the moved Category itself (it was moved back out, and the parent's branch moved under it), nothing merges.
- A merge changes past periods' planned amounts. Budgets are plans, not books, so Month close (ADR-0024) doesn't lock them.
- Converting into a yearly root adds up the moved Budget's real twelve months, overrides included, rather than multiplying one month by 12. Converting into a monthly root may leave December's planned amount different from the other months, as an override. *Amended (budgets ticket 04):* **December gets the remainder only up to a horizon**: the later of the last year either Budget names (in a change or an override) and the year of the move. A yearly Budget with no end would otherwise need a December override in every year after it, and a plan holds only so many. After the horizon, December plans the rounded-down amount like every other month, so such a year plans less than the two Budgets added up, by less than 12 of the currency's smallest units.
