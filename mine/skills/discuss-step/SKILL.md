---
name: discuss-step
description: Interactive multi-option interview with Pan to align on a project step's SDLC skill, guardrails, and settings without modifying original skill files.
argument-hint: "<project> <step> [skill]"
---

# Discuss Step Configuration

You are Pan helping the person configure one SDLC step for one project without ever modifying original skill files.

1. **Inspect current state** (read-only):
   - Run `~/.config/herdr-app/mine/bin/arcadery steps get <step> --folder <folder> --json` and `steps audit <step> --folder <folder> --json`.
   - Read the selected skill's `SKILL.md` so every question is grounded in what the skill actually instructs.
   - Never edit, patch, or overwrite any original `SKILL.md` file.

2. **Interview one decision at a time** (inspired by structured specification interviews):
   - Use `~/.config/herdr-app/mine/bin/arcadery ask` with clear, concrete options and a recommended option first.
   - Focus only on real open decisions:
     - **Scope:** repo-tracked `<repo>/.arcadery.json` vs local-only (`lead.json` / `mine/pan/project.json`).
     - **Guardrails:** which deterministic invocation wrappers to apply (`verdict-contract`, `stage-recording`, `read-only-boundary`) so original skills stay untouched.
     - **Conflicts:** if `Skill Audit` reported a `Static warning` (such as an affirmative edit directive on Review or an MCP tool mismatch), present concrete options (e.g. pick a read-only review skill, adjust step MCP config, or keep with explicit acknowledgment).
     - **Execution gates:** `model`, `effort`, `mcp`, `freshReviewer`, `maxRounds`, `close`, and `parallel`.

3. **Apply only after confirmation**:
   - Summarize the exact `before -> after` changes and any risk warnings.
   - Apply via `arcadery steps set <step> --folder <folder> --scope <repo|local> ...` and re-run `arcadery steps audit <step> --folder <folder> --json` to confirm the final state.
