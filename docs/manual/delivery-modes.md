# Delivery Modes

Arcadery supports three ways to carry a ready version through **Build -> Review -> Test -> Ship**. Your chosen mode is stored globally in `mine/mode` (not committed to git) and applies across projects.

## The Three Modes

Every primary UI occurrence of a mode includes a hoverable `(i)` info icon explaining how it runs:

| Default Label | Canonical Slug | How It Works |
| --- | --- | --- |
| **Pipeline** | `barrage` | A deterministic flow written in Go (`arcadery workflow`). Compiled code decides when each harness is called, with which skills, prompts, models/efforts, isolation, and hard caps — not LLM prompts. Drives isolated git worktrees and closes finished sessions automatically. |
| **Multi-Harness** | `flock` | The project's shepherd opens a separate live session per step on each step's configured harness (`/deliver <version>`, or `$deliver <version>` on Codex), records each verdict with `arcadery roadmap worked`, and ships. |
| **Single-Harness** | `solo` | One harness (Claude Code or Antigravity) runs every step inside the shepherd's own session using its native subagents (`/solo <version>`), with a fresh subagent reviewing each round. Runs natively on Windows without admin rights or symlinks. |

## Switching Modes & Per-Step Harnesses

- **Set mode via UI:** Click **Start** on a ready version to open `StartBox`, pick a mode, and confirm. Once a mode is set, versions start in that mode unless you switch it.
- **Set mode via CLI:**

  ```sh
  arcadery mode                     # print active canonical mode
  arcadery mode pipeline            # sets barrage
  arcadery mode multi-harness       # sets flock
  arcadery mode single-harness      # sets solo
  ```

  Canonical slugs (`barrage`, `flock`, `solo`) and case-insensitive aliases (`pipeline`, `multi-harness`, `single-harness`) are both accepted; `mine/mode` and `roadmap.json` always store the canonical slug for backwards compatibility.
- **Per-step harnesses:** Click a step's harness icon in Delivery or run `arcadery roadmap harness <build|review|test> <claude|agy|codex|grok|opencode|default>`. Note: Codex is supported for `review` only (it runs tests in an isolated worktree without modifying main), and `test` does not run on Grok or OpenCode (browser testing requires Chrome).

## Pipeline Recovery & Single-Harness Takeover

- If a **Pipeline** (`barrage`) step hits a transient machinery error (`start`, `silent`, `died`, or `error`), Pipeline retries that session once automatically.
- If machinery still fails, **Single-Harness** (`solo`) can take the version over once from the exact stage it reached (`arcadery roadmap takeover <version>`), showing a status box in Roadmap and Delivery with **Tell it again** and **Stop**.
- Anything requiring human judgement (permission prompts, decisions, account limits, or a tab you closed manually) always stops and waits for you instead of retrying blindly.

## Customizing Delivery Mode Display Names

You can rename **Pipeline**, **Multi-Harness**, and **Single-Harness** to match your team's terminology without breaking existing `roadmap.json` history or scripts:

- **In-place edit:** **Right-click** any mode label anywhere in the UI (Delivery banner, Start box, Overview cost rows, Top Rail, Sidebar version row, or Flow header) to rename or reset that mode immediately.
- **Settings modal:** Click **Mode names** in the sidebar footer (beside Theme and Settings) or the edit button on the Delivery mode banner to view, rename, or reset all three labels in one dialog.
- **CLI:**

  ```sh
  arcadery mode labels --json
  arcadery mode label barrage "Auto Flow"
  arcadery mode label barrage --reset
  arcadery mode label --reset-all
  ```

Custom labels are stored in `mine/pan/config.json` (`modeLabels`) and update live across the entire window without restarting.

## Related Pages

- [Delivery & Step Configuration](delivery-and-steps.md)
- [Walkthrough: Shipping a Version](../guides/shipping-a-version.md)
