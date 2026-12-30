## Context & Goal

<!-- Concisely explain what this PR changes, which roadmap version/spec IDs (e.g. ARC-XXX) it implements, and why. -->

The key words **MUST**, **MUST NOT**, **REQUIRED**, **SHALL**, **SHALL NOT**, **SHOULD**, **SHOULD NOT**, **RECOMMENDED**, **MAY**, and **OPTIONAL** in this description are to be interpreted as described in **RFC 2119** and **RFC 8174** when, and only when, they appear in all capitals.

---

## Normative Requirements (RFC 2119 / RFC 8174)

- The change **MUST** ...
- The change **MUST NOT** ...

---

## Acceptance Criteria (GIVEN / WHEN / THEN)

- **GIVEN** ...  
  **WHEN** ...  
  **THEN** ...

---

## Out of Scope / Excluded

- Does **not** ...

---

## Verification Evidence

- [ ] `go vet -C mine .`
- [ ] `go test -C mine ./...` (or targeted covering tests noted below)
- [ ] `herdr-app check mods/arcadery`, `mods/arcadery-sidebar`, `mods/arcadery-dialog`
- [ ] `arcadery check-clean` passes with zero private paths, secrets, or Herdr-shipped files

```text
<!-- Paste observed command results here -->
```

---

## Risk & Rollback Plan

- **Risk:** `small` | `normal` | `high`
- **Rollback:** `git revert <commit-sha>` (or `git revert <oldest>^..<newest>` for rebase merges), plus atomic rebuild of `mine/bin/arcadery` if Go files changed.

---

## Definition of Done & Contributor Attestation

- [ ] Every RFC 2119 requirement and `GIVEN`/`WHEN`/`THEN` scenario above is verified.
- [ ] Documentation (`docs/`, `README.md`, `CHANGELOG.md`) updated where user-visible behavior changed.
- [ ] All commits carry a DCO trailer (`git commit -s` -> `Signed-off-by: Name <email>`) and comply with [CLA.md](https://github.com/josebeu/arcadery/blob/main/CLA.md) and [LICENSE](https://github.com/josebeu/arcadery/blob/main/LICENSE).
- [ ] I have read and agree to the Arcadery Contributor License Agreement (CLA.md).
<!-- If you confirm in a comment instead of ticking this box, edit the PR description afterwards so the CLA check runs again. -->
