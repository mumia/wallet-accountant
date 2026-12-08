# 03: List, read and rename Realms

**What to build:** a User lists the Realms they're admitted to and reads one, and an Operator renames theirs. This also adds the shared "Operator required" check the later tickets reuse. Spec: user stories 7, 9 and 11.

**Blocked by:** 02

**Status:** ready-for-agent

- [ ] `listRealms`: the caller's Admissions, each with the Realm's name and `is_operator`. Unnamed Realms never appear
- [ ] `getRealm`: 404 when the caller has no Admission
- [ ] `changeRealm`: Operators only (403 `operator-required` otherwise). Records `realm.renamed` with the trimmed name, and refuses a blank one (422)
- [ ] One shared middleware or helper for the Operator check, used by every Operator-only operation
- [ ] `docs/architecture/consistency.md` updated
- [ ] HTTP tests: another Realm answers 404, a non-Operator gets 403, and renaming is trimmed
- [ ] The 501 stubs for these operations are deleted
- [ ] `make lint` and `make test-integration` pass

## Comments
