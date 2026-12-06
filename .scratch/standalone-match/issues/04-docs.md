# 04: Docs: ADR-0026 and the consistency map

**What to build:** record the slice's decisions in the docs. Spec: `../spec.md`, "Documentation" and "Consistency".

**Blocked by:** 01

**Status:** resolved

- [x] ADR-0026: replace the Consequence "There is still no standalone 'Match these two legs' command…" with an `*Amended (standalone Match):*` bullet: two In transit legs naming each other with opposite amounts can be Matched directly, in any month; a Match can be removed without reversing, except for inseparable legs (an automatic cash leg, or cash ↔ cash), where reversing stays the fix
- [x] ADR-0026: the In transit consequence also says a leg left by mistake can now be Matched
- [x] `docs/architecture/consistency.md`: any row tickets 02–03 didn't write (Match Transfer legs, Unmatch Transfer legs, the `reason` on Reverse Transaction (Transfer leg))
- [x] No glossary change: check that "Match", "In transit" and "Transfer leg" still read right
- [x] `.scratch/next-steps.md`: item 2 of "To specify" removed; the slice under Done once 02 and 03 are merged (the file is untracked: edit in place)

## Comments

2026-12-06, done:

- **Consistency:** tickets 02 and 03 already wrote both rows and the `reason` on "Reverse Transaction (Transfer leg)", word for word as the spec, so nothing was left to add.
- **ADR-0026:** the In transit Consequence now offers Matching first, and the "no standalone command" sentence is replaced by the *Amended (standalone Match)* bullet. The "Matching or unmatching a leg booked in a closed month is allowed" amendment already covered months, so it stays.
- **Glossary:** "Transfer leg", "In transit" (Ledger) and "Match" (shared kernel) still read right. One loose fit, left as is: "Match" says "The system suggests a Match and a User confirms it", while a standalone Match has no suggestion; the member picks both legs. Confirming is still the User's, so it isn't wrong.
- **`next-steps.md`:** item 2 removed and the slice added under Done, noting that `v0.16.0` isn't tagged yet.
