# Delivery, Step Config, Skill Audit & Risk Warnings

Every project's shepherd header (and Pan's header) provides a **Chat / Delivery** switch. **Delivery** shows the live 7-stage SDLC diagram for any version, lets you customize per-step skills and gates, and surfaces Skill Audit and Start Risk Warnings.

## Top Rail (`Line`) & Delivery Stage Diagram

- **Top Rail (`Line`):** Always visible along the right of the top bar for the active project, styled as a numbered lifecycle rail (`01 Plan` through `07 Retro`). Colored markers show step state (emerald accent = active, amber = waiting on you, green check = done, dim = ahead). Click it to jump straight into Delivery (or Chat when waiting on you).
- **7 Gated Stages:** `Plan -> Build -> Review -> Test -> Ship -> Live -> Retro`.
  - Loopback arcs show why and how many rounds a version returned from Review, Test, or Live back to Build (or back to Plan if a spec was wrong).
  - Each step card displays active worker names (or `Nobody at work now`), round count, elapsed time, and recorded per-step token totals.
- **Flow View:** Accessible from the Start box (**How `<Pipeline>` works**), showing a full-width routing overview of harnesses, models, effort levels, and isolation rules.

## Per-Project Step Configuration

Click any of the 7 stage cards in Delivery to open the **Step Configuration** modal for that project (`arcadery steps`):

- **Skill Picker:** Choose any discovered skill from **Project** (`<repo>/.claude/skills` and configured `skillDirs`), **Global** (`~/.claude/skills`), or **Arcadery** (`mine/skills`).
- **Companions & Guardrails:** Attach companion skills and deterministic invocation-time wrapper guardrails (`verdict-contract`, `stage-recording`, `read-only-boundary`).
- **Execution Controls:** Configure `model`, `effort`, `mcp` (`none`, `keep`, or a file path), `codeMode`, `parallel` (`subagents`, `swarm`, `off`), `freshReviewer` (default `true`), `maxRounds` (default `3`), and `close` (`tag`, `pr`, `none` on `ship`).
- **Storage Scope (Original `SKILL.md` Never Modified):**
  - **Repo scope (`--scope repo`, default):** Saves overrides to `<repo>/.arcadery.json` so your team shares the config in git.
  - **Local scope (`--scope local`):** Saves overrides to `mine/leads/<id>/lead.json` (or `mine/pan/project.json` for Pan — never bleeding into other projects).
- **Before & After Confirmation Diff:** Saving opens a confirmation view displaying the exact changed keys, target file path, whether git tracks that file, and any risk warnings introduced before writing atomically.
- **Discuss with Pan:** Click **Discuss with Pan** inside Step Config to start a guided interview (`discuss-step` skill) helping you choose or adapt skills for that step.

## Experimental Skill Audit

Both Delivery step cards and the Step Configuration modal display a **Skill Audit (experimental)** badge with a hover tooltip summarizing static findings (`arcadery steps audit`):

- Checks selected skills for missing workflow contracts (such as verdict format or stage recording) and read-only boundary conflicts on review/test steps.
- Negation-aware scanning avoids false positives on rules that prohibit edits (for example, "never edit files" or "must not commit").
- Advisory only — never blocks saving your configuration. It is a heuristic static text check and does **not** certify helper `scripts/` payloads, hidden Unicode smuggling, or runtime behavior of third-party skills.

## Start Risk Warnings & Re-Arming Acknowledgments

Pressing **Start** on a version when the project's step configuration contains unacknowledged high-risk settings (such as disabling `freshReviewer` on Review or lowering safety guardrails) opens the **Start Risk Warning** dialog (`arcadery steps risks` / `arcadery steps ack`):

- Each risk is listed with severity and plain-English explanation and requires an explicit checkbox acknowledgment before starting.
- Acknowledgments are stored in `~/.cache/mine/risk-acks.json` keyed by the **config hash** of that step. Whenever any setting on that step changes, the hash changes and the warning automatically re-arms.

## Related Pages

- [Delivery Modes](delivery-modes.md)
- [Walkthrough: Step Config, Skill Audit & Risk Warnings](../guides/step-config-and-risks.md)
