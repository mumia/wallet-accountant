# 06: Hand-off note for `wallet-accountant-ui`

**What to build:** once tickets 01–04 are merged, write a note for the UI repo explaining what the API adds since `v0.12.0`, so the UI's spec can be written from it. It goes in the UI repo's `.scratch/rules-and-suggestions/issues/` as a `needs-triage` issue, following that repo's `docs/agents/issue-tracker.md`.

**Blocked by:** 02, 04

**Status:** ready-for-agent

- [ ] **Not breaking:** every addition is optional to read, so `v0.13.0` can be deployed ahead of the UI
- [ ] `category_suggestions` on pending rows: pre-select a single suggestion on the review screen; show a **conflict** (two or more `RULE` suggestions) as a choice the User must make; label each by source ("Rule: <name>", "Learned", "Similar")
- [ ] `category_source` on Accepted rows, to show why a Category is there
- [ ] Rules management: list, create, edit, delete, enable and disable, with the validation reasons and `rule-name-taken` mapped to field errors
- [ ] The retroactive flow: preview (paginated, current → new Category, overlap flag), confirm with `expected_count`, `rule-preview-stale` meaning "preview again"; always on a change to conditions or Category, optional on create and enable, never on a rename
- [ ] Rule applications: history per Rule, items with outcomes, undo with the `restored` and `skipped` counts
- [ ] Suggest a "Create a Rule from this row" shortcut on the review screen (Party `EQUALS`, direction, the chosen Category), left to the UI's spec
- [ ] Examples: a pending row with a learned suggestion, one with a conflict, an Accepted row's source, a Rule, a preview page, an undo result
- [ ] The tag to pin (`v0.13.0`)

## Comments
