# 04: Hand-off note for `wallet-accountant-ui`

**What to build:** once tickets 01 and 02 are merged, write a note for the UI repo explaining what changed in the API since `v0.11.0`, so the UI's spec can be written from it. It goes in the UI repo's `.scratch/party-names/issues/` as a `needs-triage` issue, following that repo's `docs/agents/issue-tracker.md`.

**Blocked by:** 01, 02

**Status:** ready-for-agent

- [ ] **First, the breaking change:** every `payee` the UI reads or sends becomes `party` (`Transaction`, `CashTransactionCreation`, `ImportedTransaction`, `ParsedStatementRow`, and the suggestions read through them). Name the UI files that read or send `payee`. Don't deploy `v0.12.0` ahead of that UI change
- [ ] The label: "Other party" wherever the UI showed "Payee"
- [ ] The new fields: `CsvColumns.payer` and `CsvColumns.merchant` in the mapping editor; `bank_names` on Imported transactions and the mapping test
- [ ] The rule, so the UI can explain the name without working it out: merchant, then payee (money out) or payer (money in), then the other, then empty. The UI shows `party` and never derives it
- [ ] A suggestion for showing `bank_names` (for example, a detail under the Party on the review screen and in the mapping test), left to the UI's spec
- [ ] Examples: a mapping with all three columns, a mapping-test row, an incoming and a card Imported transaction with `party` and `bank_names`
- [ ] The tag to pin (`v0.12.0`)

## Comments
