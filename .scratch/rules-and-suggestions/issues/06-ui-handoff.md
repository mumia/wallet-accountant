# 06: Hand-off note for `wallet-accountant-ui`

**What to build:** once tickets 01–04 are merged, write a note for the UI repo explaining what the API adds since `v0.12.0`, so the UI's spec can be written from it. It goes in the UI repo's `.scratch/rules-and-suggestions/issues/` as a `needs-triage` issue, following that repo's `docs/agents/issue-tracker.md`.

**Blocked by:** 02, 04

**Status:** resolved

- [x] **Not breaking:** every addition is optional to read, so `v0.13.0` can be deployed ahead of the UI
- [x] `category_suggestions` on pending rows: pre-select a single suggestion on the review screen; show a **conflict** (two or more `RULE` suggestions) as a choice the User must make; label each by source ("Rule: <name>", "Learned", "Similar")
- [x] `category_source` on Accepted rows, to show why a Category is there
- [x] Rules management: list, create, edit, delete, enable and disable, with the validation reasons and `rule-name-taken` mapped to field errors
- [x] The retroactive flow: preview (paginated, current → new Category, overlap flag), confirm with `expected_count`, `rule-preview-stale` meaning "preview again"; always on a change to conditions or Category, optional on create and enable, never on a rename
- [x] Rule applications: history per Rule, items with outcomes, undo with the `restored` and `skipped` counts
- [x] Suggest a "Create a Rule from this row" shortcut on the review screen (Party `EQUALS`, direction, the chosen Category), left to the UI's spec
- [x] Examples: a pending row with a learned suggestion, one with a conflict, an Accepted row's source, a Rule, a preview page, an undo result
- [x] The tag to pin (`v0.13.0`)

## Comments

- 2026-12-01: written as `../wallet-accountant-ui/.scratch/rules-and-suggestions/issues/01-backend-hand-off.md` (`needs-triage`), from the contract on `rules-05-glossary-and-docs`. It says `v0.13.0` isn't tagged yet, because tickets 03–05 are still open as chained branches. Two things it flags that the spec didn't: suggestions are worked out only by `listImportedTransactions` (Keep's answer has none), and `category_source` is only on Imported transactions, so the Transactions tab would have to join on `imported_transaction_id` to show it.
