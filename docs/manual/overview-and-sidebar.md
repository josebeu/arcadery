# Overview & Sidebar

Arcadery organizes your entire multi-project agent workspace around three persistent surfaces: the **Overview** command center, the **left Sidebar**, and the **bottom Harness & Limits Bar**.

## Overview Command Center

Open Overview from the **Overview** button at the top of the sidebar (or `cmd-alt-0`).

Overview brings together:

- **Masthead & Setup CTA:** Shows the `Arcadery` wordmark, compiled build version, and — when no projects are configured yet — the **Setup Wizard** and **Auto-map my skills** cards.
- **Open Ask Forms:** Any pending `arcadery ask` decision appears directly on Overview so you can click your choice without switching tabs.
- **Project Cards:** One card per project with a shepherd showing its avatar and state (`idle`, `working`, `blocked`), live workflow stage badge, a direct jump into **Delivery**, and active child sessions as a tree.
- **Action Dock:** Provides **Ask Pan** and **Back to session** controls.
- **Loose / External Agents:** Lists live non-project sessions grouped by status (`Needs you`, `Working`).
- **7-Day Prompt Size & Cache Hit Stats:** Powered by `arcadery prompts`, showing average prompt size sent to each harness (`Claude Code`, `Antigravity`, `Codex`, `Grok Build`, `OpenCode`) over the last 7 days, with median size, cache-hit percentage, and turn counts on hover.
- **Service Quota Cards:** Live usage windows and reset countdowns across your connected harnesses.

Navigation keys inside Overview: `j` / `k` or arrow keys move selection, `Enter` opens, `Esc` returns to your session.

## Left Sidebar

The sidebar can be kept open (`268px` default) or folded into a compact `72px` icon rail.

From top to bottom:

1. **Overview button & Search:** Opens Overview or Arcadery's project/session search picker.
2. **Active:** Shows only live sessions currently in **Needs you** or **Working** state (no idle clutter).
3. **Waiting / Ask cards:** Amber decision cards whenever an agent is waiting for your choice.
4. **Projects tree:** Each project folder with its **Shepherd** and live child sessions nested underneath (subagents stay hidden and lend their state to the parent session). Active versions show a compact 7-segment progress row.
5. **Pan card:** Fixed near the foot of the sidebar with Pan's vector portrait reflecting his mood (`idle`, `working`, `blocked`, `off`), active Arcadery version row when a release is running, and worktree crew sessions. Clicking Pan opens Pan's view (or `cmd-alt-j`), with a **Chat / Delivery** toggle, **Setup Wizard**, **Restart only**, and **Update and restart** header buttons.
6. **Footer controls:** Visible buttons for **Theme**, **Mode names**, and **Settings**, plus live stage counts (`Needs you`, `Working`, `Idle`).

## Bottom Harness Switcher & Limits Bar

Running along the bottom edge of the window, the bar merges harness switching with live usage meters for **Claude**, **Antigravity**, **Codex**, **Grok Build**, **OpenCode**, and **Mistral Vibe**:

- The **active harness** is expanded with an emerald top bar and live usage meters (`5h` / `week` percentages and reset countdowns).
- **Inactive harnesses** stay compact with their icon and stacked percentage readings (full details and forecast on hover).
- **Click any inactive harness** to move Pan and your shepherds together onto that harness (`arcadery on <agent>`), carrying conversation context along via `LAST.md`.

## Related Pages

- [Roadmap](roadmap.md)
- [Delivery & Step Configuration](delivery-and-steps.md)
- [Asks, Themes & Shortcuts](asks-and-themes.md)
