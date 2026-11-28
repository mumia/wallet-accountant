# 04: Hand-off note for `wallet-accountant-ui`

**What to build:** once tickets 01 and 02 are merged, write a note for the UI repo explaining what changed in the API since `v0.11.0`, so the UI's spec can be written from it. It goes in the UI repo's `.scratch/party-names/issues/` as a `needs-triage` issue, following that repo's `docs/agents/issue-tracker.md`.

**Blocked by:** 01, 02

**Status:** resolved

- [x] **First, the breaking change:** every `payee` the UI reads or sends becomes `party` (`Transaction`, `CashTransactionCreation`, `ImportedTransaction`, `ParsedStatementRow`, and the suggestions read through them). Name the UI files that read or send `payee`. Don't deploy `v0.12.0` ahead of that UI change
- [x] The label: "Other party" wherever the UI showed "Payee"
- [x] The new fields: `CsvColumns.payer` and `CsvColumns.merchant` in the mapping editor; `bank_names` on Imported transactions and the mapping test
- [x] The rule, so the UI can explain the name without working it out: merchant, then payee (money out) or payer (money in), then the other, then empty. The UI shows `party` and never derives it
- [x] A suggestion for showing `bank_names` (for example, a detail under the Party on the review screen and in the mapping test), left to the UI's spec
- [x] Examples: a mapping with all three columns, a mapping-test row, an incoming and a card Imported transaction with `party` and `bank_names`
- [x] The tag to pin (`v0.12.0`)

## Comments

2026-11-28: written as `../wallet-accountant-ui/.scratch/party-names/issues/01-backend-hand-off.md` (`needs-triage`, waits on backend).

- **Written before the merge**, as statement-transfers' hand-off was: tickets 01 and 02 are committed on `party-rename` but not merged, so `v0.12.0` isn't tagged. The note says so and to pin `v0.12.0` once it exists.
- **Breaking change first:** it names the UI files that read or send `payee` (`review-table.tsx`, `record-transaction-sheet.tsx`, `mapping-test.tsx`, the mocks, two e2e specs) and says not to deploy `v0.12.0` to the local cluster ahead of them.
- **Labels:** "Other party" for the four strings that say Payee for this name (To review's column header, Record a Transaction's label, help and too-long message, the mapping test's column); the mapping editor's column picker keeps "Payee", the bank's word.
- **Mapping editor:** `columnFields` in `src/lib/csv-mapping.ts` and the mock's `csv-mapping-rules.ts` need `payer` and `merchant`.

