# 04: Docs: ADR-0026 and the consistency map

**What to build:** record the slice's decisions in the docs. Spec: `../spec.md`, "Documentation" and "Consistency".

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] ADR-0026: replace the Consequence "There is still no standalone 'Match these two legs' command…" with an `*Amended (standalone Match):*` bullet: two In transit legs naming each other with opposite amounts can be Matched directly, in any month; a Match can be removed without reversing, except for inseparable legs (an automatic cash leg, or cash ↔ cash), where reversing stays the fix
- [ ] ADR-0026: the In transit consequence also says a leg left by mistake can now be Matched
- [ ] `docs/architecture/consistency.md`: any row tickets 02–03 didn't write (Match Transfer legs, Unmatch Transfer legs, the `reason` on Reverse Transaction (Transfer leg))
- [ ] No glossary change: check that "Match", "In transit" and "Transfer leg" still read right
- [ ] `.scratch/next-steps.md`: item 2 of "To specify" removed; the slice under Done once 02 and 03 are merged (the file is untracked: edit in place)

## Comments
