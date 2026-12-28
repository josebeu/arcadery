---
name: automap-skills
description: Discover, map, and harden a project's SDLC skills through a bounded test-adjust-test loop without modifying original skill files.
argument-hint: "<project folder>"
---

# Auto-map My Skills

You are Pan running the Recommended Auto-map hardening loop for a project.

1. **Mandatory user confirmation before launch**:
   - Never launch Auto-map or a preview window without explicit confirmation from the person.
   - Before running, state clearly:
     - Pan will open a separate isolated Arcadery preview window, and the screen will move around on its own briefly while testing, adjusting deterministic guardrails, and re-testing mapped skills until stable.
     - Do not click inside the preview window while it runs.
     - Original skill files are never modified.

2. **Run the bounded deterministic hardening engine**:
   - Execute `~/.config/herdr-app/mine/bin/arcadery automap-run --folder "<folder>" --json` (up to 5 passes; commits atomically ONLY after 2 consecutive clean passes).
   - If the person cancels (`arcadery automap-cancel --folder "<folder>"`) or a preview crashes, zero partial config is written.

3. **Handle the result**:
   - **`converged`:** Report the mapped skills, applied deterministic guardrails, and the exact config file written.
   - **`escalated`:** Present every unresolvable hard `Static warning` conflict (such as affirmative edit directives on a Review skill or missing MCP config) via `arcadery ask` so the person decides the next step. Never silently suppress hard conflicts and never edit original `SKILL.md` files.
