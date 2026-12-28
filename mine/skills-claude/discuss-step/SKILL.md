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

2. **Interview one decision at a time**:
   - Use `~/.config/herdr-app/mine/bin/arcadery ask` with clear, concrete options and a recommended option first.
   - Cover only real open decisions:
     - **Scope:** repo-tracked `<repo>/.arcadery.json` vs local-only (`lead.json` / `mine/pan/project.json`).
     - **Guardrails:** deterministic invocation wrappers (`verdict-contract`, `stage-recording`, `read-only-boundary`) so original skills remain untouched.
     - **Conflicts:** resolve any `Static warning` from `Skill Audit` (e.g. read-only boundary on Review or MCP configuration) with explicit user consent.
     - **Execution gates:** `model`, `effort`, `mcp`, `freshReviewer`, `maxRounds`, `close`, and `parallel`.

3. **Apply only after confirmation**:
   - Present the exact `before -> after` diff and any risk warnings.
   - Apply via `arcadery steps set <step> --folder <folder> --scope <repo|local> ...` and verify with `arcadery steps audit <step> --folder <folder> --json`.
