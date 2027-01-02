# What's new in Arcadery

All notable changes to Arcadery are written here. The format is [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning 2.0.0](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.3.1-2] - 2027-01-02

### Added

- Pan and the shepherds can run on Mistral Vibe (`vibe`): press its name in the bottom bar, or run `arcadery on vibe`. Their conversation comes along, as on the other harnesses. Build, review and test steps don't run on Vibe yet and go to Claude Code instead, and the bar shows no usage limits for it.
- A release can be numbered `X.Y.Z-N`, an extra one after `X.Y.Z`. It is never offered as an update: download it by hand. Strict Semantic Versioning would put it before `X.Y.Z`.

## [1.3.1] - 2027-01-01

### Added

- You can build two versions of a project at the same time. Start is pressable only when a version needs nothing that hasn't shipped and changes nothing a running version is changing. Otherwise the button is greyed and says why.
- Plan is greyed too, and says why, while a version needs one that hasn't shipped or can't run beside one that is running.
- An opened version shows what it needs, what needs it, and which versions it can't run beside.
- When two versions run side by side, Arcadery checks what each one really changed before its review, its test and its release. They ship one at a time, in number order.
- `shared_files` in `roadmap.json` names files every version may add to, like a changelog.
- While a Single-Harness version is built or reviewed by subagents on Claude Code, the Roadmap, Delivery, the top bar and the Overview show how many are working and how many are done.
- `arcadery roadmap order --json` and `arcadery roadmap working --json` give the same answers to your own scripts.
- `arcadery export-clean` refuses to export, and writes nothing, when a file still has the name of one of your own projects or shepherds.

### Changed

- The skills use no Claude subagent below Sonnet on medium effort. Haiku is no longer used.
- Specs turn to In progress when their version starts, in every mode, and back to To do when it returns to planning.
- Two Pipeline runs in one project no longer start together, also when the folder is written in another case or reached through a link.

## [1.3.0] - 2027-01-01

### Added

- Reviews can now work from a safe copy of the exact version being reviewed. `arcadery evidence snapshot` makes that copy without using the network or running anything that comes with the code, and leaves out your stashes and discarded work.
- `arcadery evidence run` and `arcadery evidence attach` keep the results of checks a reviewer can't run, and `arcadery evidence verify` tells you if a result was changed or cut short by accident, or belongs to another version. A result is not saved when it contains a key or token in a format Arcadery recognizes. It can't recognize every password, so check what you share.
- A passed review can record which evidence it was based on. This is optional, and only a fingerprint is kept in the roadmap.

### Fixed

- On Windows, a project at the top of a drive or a shared folder no longer gives Antigravity sessions access to a folder outside the project.
- When a project's shepherd works in a subfolder, its Antigravity session now gets access to the project's own worktrees folder instead of one named after the subfolder.

## [1.2.2] - 2026-12-31

### Added

- Delivery now has a Dynamic workflows switch when your shepherd runs on Claude Code, letting Single-Harness versions opt into Claude Code dynamic workflows (applies to sessions started or resumed afterwards). A Dynamic workflows badge appears beside the mode for versions started with it enabled, and in the Start box when eligible.
- `arcadery dynamic [on|off]` lets you inspect or change the switch from the command line, and token and prompt counts now include Claude Code workflow agent transcripts without double counting.

## [1.2.1] - 2026-12-30

### Added

- You can now check for, install, and roll back Arcadery updates from the version label in the header or with `arcadery update`. Updates verify checksums before changing files, keep your settings, keys, and Herdr files untouched, and roll back automatically if an install fails.
- When an in-progress Single-Harness or Multi-Harness version is paused with no active agent running, Roadmap and Delivery now show a Continue card naming the current stage and round so you can resume without starting over. On Single-Harness, Continue is disabled with a plain explanation when the active harness is not Claude Code or Antigravity.

### Fixed

- Pressing Start while you have unsent text in the shepherd's chat now shows a clear waiting message with a Cancel button in both Roadmap and Delivery, and plan, start, and recovery messages keep separate status tracking so they do not overwrite each other.
- On Windows, sending messages to a shepherd no longer loses status updates when the status file is read while being replaced.

## [1.2.0] - 2026-12-30

### Added

- Every release now comes as ready-made downloads for macOS, Linux and Windows, each with a checksum and a signed record of how it was built, so you can check that what you install is what was published.
- Every change to Arcadery is now checked automatically before it goes in: that it builds and works on macOS, Linux and Windows, that it carries no secrets or private paths, that its licenses are in order, and that the links in the documentation work.
- The README shows which standards Arcadery meets, each with the live result of its own check.
- `arcadery docs-check` finds broken links and missing pictures in the documentation.

### Fixed

- On Windows, Stop now ends a run properly: it shows as stopped, and Continue carries on from there.
- On Windows, what Antigravity used is now counted for the project it worked in.

## [1.1.0] - 2026-12-28

### Added

- Arcadery now has a complete human user manual under `docs/manual/` covering installation, Pan's Setup Wizard and Auto-map, Overview and the sidebar, SemVer and Jira roadmaps, Delivery step configuration, Skill Audit and risk warnings, delivery modes, Ask cards, themes, keyboard shortcuts, CLI commands, troubleshooting, and the open standards and research behind Arcadery.
- Six new visual walkthrough guides under `docs/guides/` walk through real end-to-end flows with sanitized screenshots and looping inline animations: first-run setup, Auto-map, planning and starting a SemVer version or Jira story, configuring steps and risk warnings, answering agent asks, and shipping.

### Changed

- The repository `README.md` is redesigned as a high-contrast dark/light landing page with automatic dark and light hero and architecture visuals, a live Delivery showcase, theme previews, standards and research credits, and collapsible reference drawers.
- Clean shareable exports now include `docs/` and `CHANGELOG.md` automatically while continuing to guard against private paths or secrets, and panel previews can now capture sanitized Ask cards.

## [1.0.0] - 2026-12-28

### Added

- Each project can now configure its own skills and settings per workflow step directly from the Delivery view: click any step card to pick Project, Global, or Arcadery skills, choose companion skills and gate settings, review a before-and-after confirmation diff with risk warnings before saving, or click Discuss with Pan for a guided setup interview. Original skill files are never modified.
- Delivery and Step Configuration now show an experimental Skill Audit badge with a hover explanation that flags missing workflow hooks or read-only conflicts without false positives, and pressing Start with unacknowledged risky settings opens a Risk Warning dialog with per-risk acknowledgments that automatically re-arm whenever a step changes.
- First-run installs now greet you with Pan's Setup Wizard on Overview (and from Pan's header anytime) to add SemVer or Jira projects without symlinks, alongside Recommended Auto-map my skills, which discloses screen movement up front and hardens deterministic guardrails in an isolated preview loop with instant cancel rollback.

### Changed

- Delivery modes are now named Pipeline, Multi-Harness, and Single-Harness across the app, each with a hover info icon explaining how it works. Right-click any mode label or open Mode names from the sidebar or Delivery banner to customize or reset the display names anytime while keeping older roadmap history intact.

## [0.9.0] - 2026-12-27

### Added

- Arcadery now runs Solo natively on Windows with Herdr and Claude Code without admin rights or symlinks: managed skills are copied safely without touching existing user or company skills, file locks and process checks work natively on Windows, and the panel preview tool runs without Unix shell wrappers.
- Roadmaps now support opt-in Jira mode with Epics, Stories, and nested Specs: the Roadmap panel groups open stories under collapsible Epics with clickable Open in Jira links and a Story picker in New idea, Delivery and the top Line show Epic breadcrumbs, branches follow `story/<KEY>`, and stories close via merged PRs instead of requiring version tags.

## [0.8.1] - 2026-12-27

### Fixed

- The Roadmap and Delivery panels now pick up every roadmap update right away, so a version never stays stuck showing Planning after your shepherd finishes planning or while the window was hidden.

## [0.8.0] - 2026-12-27

### Added

- Projects and shepherds can now keep or point to their own MCP server configurations and allow custom enterprise Claude model IDs without silent fallbacks, and Antigravity sessions no longer fall back to Claude Opus/Sonnet.

### Changed

- Every groomed roadmap spec now follows clear structured sections, requirements, acceptance scenarios, and a Definition of Done, and the Roadmap panel renders headings and bullet lists cleanly instead of one long block of text.
- Arcadery's internal layout, mods, helper binary, and roadmap IDs are unified around Pan, Arcadery, and `ARC-` while keeping existing conversations and running sessions intact across the upgrade.
- The top bar and Overview now display the running Arcadery build version under the wordmark instead of a static label, and a new clean-export check prepares a standalone public copy free of personal data or Herdr-shipped files.

### Fixed

- Pressing Plan now survives window reloads and hidden windows: stale planning marks clear automatically even while Arcadery is hidden, in-flight sends keep showing status with a plain-English hold note and a Cancel button, and waiting on a draft never blocks other roadmap updates.

## [0.7.12] - 2026-12-27

### Added

- The Overview dashboard now shows the average prompt size sent to each harness (Claude Code, Antigravity, Codex, Grok Build, and OpenCode) over the last 7 days, with median, cache-hit rate, and turn counts on hover.

### Changed

- Arcadery's public licensing is updated to Elastic License 2.0 with trademark policy, contributor agreement (CLA), and third-party notices for upstream Herdr.

### Fixed

- Antigravity sessions for Pan and every shepherd no longer load Herdr's 95 KB manual into every turn, cutting roughly 24 KB of wasted context per message while keeping Pan's and each shepherd's role active across every compaction.

## [0.7.11] - 2026-12-23

### Added

- The box of a version Solo took over from Barrage has a Stop while it waits, and shows its date as 22 Dec, 15:52.
- For agents working on Arcadery: `arcadery preview` shows a changed panel in a second window and takes pictures of it before it is merged.

### Changed

- After you press Plan, the button says Sending and then Planning, and can't be pressed again until the version is ready or your shepherd has left the work. A message still waiting behind unsent text in the shepherd's chat says so, instead of "Sent".
- While a start is being sent, Cancel and the other ways can't be pressed.
- On the Overview, versions from before Barrage, Flock and Solo are listed as Older. Solo's Review step says that a fresh subagent does it.

### Fixed

- A stopped Barrage names only the sessions that are still open, and why. It mentions Continue only where that button is there, and Dismiss is there whenever its card is waiting for you.
- Leaving "How Barrage works" by another button than Back shows Pan's chat or Delivery again the next time you open it.

## [0.7.10] - 2026-12-22

### Added

- Your mode, Barrage, Flock or Solo, is remembered for all projects. The start box shows it first, and starting a version another way makes that your mode. Once a mode is set, nothing starts in another one; with none set yet, the first version you start sets it.

### Changed

- In Flock and Solo, a version that a review or test refused goes on only when that same reviewer or tester passes it, or a new commit is checked.
- A version can be closed only with its tag and its entry here.

### Fixed

- When Solo takes over from Barrage, it finds the work already built, also when Barrage's folder is gone. If the shepherd is busy for a moment or Claude is near a limit, it is asked again every 5 minutes. Stop works during the handover too.

## [0.7.9] - 2026-12-22

### Added

- When Barrage breaks down, it opens the session that failed once more. If that doesn't help, Solo takes the version over, once, and carries on from the step it had reached. A question, a permission or a decision still waits for you.
- The Roadmap and Delivery say that Solo has the version, since when and why.
- If Solo doesn't react, you are told, with a button to tell it again.

### Changed

- When Barrage stops, it names the sessions it left open and the one Continue goes back to.

## [0.7.8] - 2026-12-22

### Added

- Choose how a version is built: Barrage, Flock or Solo.
- The Roadmap has a Plan button until a version is ready to start.

## [0.7.7] - 2026-12-22

### Added

- Barrage can review a version with Codex. The reviewer works in its own copy of the project, where it can run the tests, and it can't write in your main copy.
- Codex sessions show the tokens they used, like the others.

### Changed

- Codex is offered for reviews only. Builds and tests stay on the other agents, and the reason is shown if you try.
- OpenCode in Barrage uses the local Qwen model on Splash. If Splash isn't running, Barrage says so before it starts.

[Unreleased]: https://github.com/josebeu/arcadery/compare/v1.3.1-2...HEAD
[1.3.1-2]: https://github.com/josebeu/arcadery/compare/v1.3.1...v1.3.1-2
[1.3.1]: https://github.com/josebeu/arcadery/compare/v1.3.0...v1.3.1
[1.3.0]: https://github.com/josebeu/arcadery/compare/v1.2.2...v1.3.0
[1.2.2]: https://github.com/josebeu/arcadery/compare/v1.2.1...v1.2.2
[1.2.1]: https://github.com/josebeu/arcadery/compare/v1.2.0...v1.2.1
[1.2.0]: https://github.com/josebeu/arcadery/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/josebeu/arcadery/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/josebeu/arcadery/releases/tag/v1.0.0
