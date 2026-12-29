# What's new in Arcadery

## 1.2.0 (2026-12-29)

- Every release now comes as ready-made downloads for macOS, Linux and Windows, each with a checksum and a signed record of how it was built, so you can check that what you install is what was published.
- Every change to Arcadery is now checked automatically before it goes in: that it builds and works on macOS, Linux and Windows, that it carries no secrets or private paths, that its licenses are in order, and that the links in the documentation work.
- The README shows the state of those checks at a glance.
- `arcadery docs-check` finds broken links and missing pictures in the documentation.

## 1.1.0 (2026-12-28)

- Arcadery now has a complete human user manual under `docs/manual/` covering installation, Pan's Setup Wizard and Auto-map, Overview and the sidebar, SemVer and Jira roadmaps, Delivery step configuration, Skill Audit and risk warnings, delivery modes, Ask cards, themes, keyboard shortcuts, CLI commands, troubleshooting, and the open standards and research behind Arcadery.
- Six new visual walkthrough guides under `docs/guides/` walk through real end-to-end flows with sanitized screenshots and looping inline animations: first-run setup, Auto-map, planning and starting a SemVer version or Jira story, configuring steps and risk warnings, answering agent asks, and shipping.
- The repository `README.md` is redesigned as a high-contrast dark/light landing page with automatic dark and light hero and architecture visuals, a live Delivery showcase, theme previews, standards and research credits, and collapsible reference drawers.
- Clean shareable exports now include `docs/` and `CHANGELOG.md` automatically while continuing to guard against private paths or secrets, and panel previews can now capture sanitized Ask cards.

## 1.0.0 (2026-12-28)

- Each project can now configure its own skills and settings per workflow step directly from the Delivery view: click any step card to pick Project, Global, or Arcadery skills, choose companion skills and gate settings, review a before-and-after confirmation diff with risk warnings before saving, or click Discuss with Pan for a guided setup interview. Original skill files are never modified.
- Delivery and Step Configuration now show an experimental Skill Audit badge with a hover explanation that flags missing workflow hooks or read-only conflicts without false positives, and pressing Start with unacknowledged risky settings opens a Risk Warning dialog with per-risk acknowledgments that automatically re-arm whenever a step changes.
- Delivery modes are now named Pipeline, Multi-Harness, and Single-Harness across the app, each with a hover info icon explaining how it works. Right-click any mode label or open Mode names from the sidebar or Delivery banner to customize or reset the display names anytime while keeping older roadmap history intact.
- First-run installs now greet you with Pan's Setup Wizard on Overview (and from Pan's header anytime) to add SemVer or Jira projects without symlinks, alongside Recommended Auto-map my skills, which discloses screen movement up front and hardens deterministic guardrails in an isolated preview loop with instant cancel rollback.

## 0.9.0 (2026-12-27)

- Arcadery now runs Solo natively on Windows with Herdr and Claude Code without admin rights or symlinks: managed skills are copied safely without touching existing user or company skills, file locks and process checks work natively on Windows, and the panel preview tool runs without Unix shell wrappers.
- Roadmaps now support opt-in Jira mode with Epics, Stories, and nested Specs: the Roadmap panel groups open stories under collapsible Epics with clickable Open in Jira links and a Story picker in New idea, Delivery and the top Line show Epic breadcrumbs, branches follow `story/<KEY>`, and stories close via merged PRs instead of requiring version tags.

## 0.8.1 (2026-12-27)

- The Roadmap and Delivery panels now pick up every roadmap update right away, so a version never stays stuck showing Planning after your shepherd finishes planning or while the window was hidden.

## 0.8.0 (2026-12-27)

- Every groomed roadmap spec now follows clear structured sections, requirements, acceptance scenarios, and a Definition of Done, and the Roadmap panel renders headings and bullet lists cleanly instead of one long block of text.
- Pressing Plan now survives window reloads and hidden windows: stale planning marks clear automatically even while Arcadery is hidden, in-flight sends keep showing status with a plain-English hold note and a Cancel button, and waiting on a draft never blocks other roadmap updates.
- Arcadery's internal layout, mods, helper binary, and roadmap IDs are unified around Pan, Arcadery, and `ARC-` while keeping existing conversations and running sessions intact across the upgrade.
- The top bar and Overview now display the running Arcadery build version under the wordmark instead of a static label, and a new clean-export check prepares a standalone public copy free of personal data or Herdr-shipped files.
- Projects and shepherds can now keep or point to their own MCP server configurations and allow custom enterprise Claude model IDs without silent fallbacks, and Antigravity sessions no longer fall back to Claude Opus/Sonnet.

## 0.7.12 (2026-12-27)

- Antigravity sessions for Pan and every shepherd no longer load Herdr's 95 KB manual into every turn, cutting roughly 24 KB of wasted context per message while keeping Pan's and each shepherd's role active across every compaction.
- The Overview dashboard now shows the average prompt size sent to each harness (Claude Code, Antigravity, Codex, Grok Build, and OpenCode) over the last 7 days, with median, cache-hit rate, and turn counts on hover.
- Arcadery's public licensing is updated to Elastic License 2.0 with trademark policy, contributor agreement (CLA), and third-party notices for upstream Herdr.

## 0.7.11 (2026-12-23)

- After you press Plan, the button says Sending and then Planning, and can't be pressed again until the version is ready or your shepherd has left the work. A message still waiting behind unsent text in the shepherd's chat says so, instead of "Sent".
- The box of a version Solo took over from Barrage has a Stop while it waits, and shows its date as 22 Dec, 15:52.
- A stopped Barrage names only the sessions that are still open, and why. It mentions Continue only where that button is there, and Dismiss is there whenever its card is waiting for you.
- While a start is being sent, Cancel and the other ways can't be pressed.
- On the Overview, versions from before Barrage, Flock and Solo are listed as Older. Solo's Review step says that a fresh subagent does it.
- Leaving "How Barrage works" by another button than Back shows Pan's chat or Delivery again the next time you open it.
- For agents working on Arcadery: `arcadery preview` shows a changed panel in a second window and takes pictures of it before it is merged.

## 0.7.10 (2026-12-22)

- Your mode, Barrage, Flock or Solo, is remembered for all projects. The start box shows it first, and starting a version another way makes that your mode. Once a mode is set, nothing starts in another one; with none set yet, the first version you start sets it.
- In Flock and Solo, a version that a review or test refused goes on only when that same reviewer or tester passes it, or a new commit is checked.
- A version can be closed only with its tag and its entry here.
- When Solo takes over from Barrage, it finds the work already built, also when Barrage's folder is gone. If the shepherd is busy for a moment or Claude is near a limit, it is asked again every 5 minutes. Stop works during the handover too.

## 0.7.9 (2026-12-22)

- When Barrage breaks down, it opens the session that failed once more. If that doesn't help, Solo takes the version over, once, and carries on from the step it had reached. A question, a permission or a decision still waits for you.
- The Roadmap and Delivery say that Solo has the version, since when and why.
- If Solo doesn't react, you are told, with a button to tell it again.
- When Barrage stops, it names the sessions it left open and the one Continue goes back to.

## 0.7.8 (2026-12-22)

- Choose how a version is built: Barrage, Flock or Solo.
- The Roadmap has a Plan button until a version is ready to start.

## 0.7.7 (2026-12-22)

- Barrage can review a version with Codex. The reviewer works in its own copy of the project, where it can run the tests, and it can't write in your main copy.
- Codex is offered for reviews only. Builds and tests stay on the other agents, and the reason is shown if you try.
- OpenCode in Barrage uses the local Qwen model on Splash. If Splash isn't running, Barrage says so before it starts.
- Codex sessions show the tokens they used, like the others.
