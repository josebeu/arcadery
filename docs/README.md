# Arcadery Documentation

Welcome to the human documentation for **Arcadery** — the agentic delivery workspace and orchestration layer built on top of the [Herdr](https://herdr.dev) desktop app.

Return to the repository overview: [README.md](../README.md) · Release notes: [CHANGELOG.md](../CHANGELOG.md)

## Canonical Folder Structure

All human-facing documentation lives under `docs/` in a predictable layout:

```text
docs/
├── README.md        # Documentation hub, folder map, and conventions
├── manual/          # Plain-language reference covering every feature, button, setting, and CLI command
├── guides/          # Step-by-step end-to-end visual walkthrough guides
└── media/           # Sanitized PNG screenshots and inline animated WebP clips
    └── readme/      # Flat dark/light SVG brand and architecture assets for README.md
```

## Documentation Conventions

These conventions are the single source of truth for human docs and for automated link/structure validation (`1.2.0` CI gate):

- **Filenames:** Lowercase kebab-case (`[a-z0-9-]+` plus extension), except `docs/README.md`.
- **Relative links only:** All internal doc links and embedded media MUST use relative paths resolving to tracked files in this repository. Never commit machine-local paths or depend on external image CDNs. The one exception is this repository's status badges: GitHub's own workflow badges and `https://img.shields.io/github/…` badges of `josebeu/arcadery`. `arcadery docs-check` refuses any other remote image.
- **Sanitized visuals:** Every screenshot and animated clip under `docs/media/` MUST be captured against fictional sample fixtures (never a live user workspace, real personal projects, or private paths).
- **Media footprint:** High-DPI PNG screenshots MUST stay `<= 1 MB`; inline looping animated WebP clips MUST carry valid `RIFF....WEBP` headers and stay `<= 2 MB`.
- **Clean export:** All text files under `docs/` (`.md` and `.svg`) are included in `arcadery export-clean` and scanned by `arcadery check-clean` for private home paths and secret patterns.
- **Human voice:** Plain English written for people using Arcadery (not agent system prompts). Call the product **Arcadery**; reference Herdr only when explaining the upstream desktop host prerequisite or Apache-2.0 attribution.

## User Manual

1. [Installation](manual/installation.md) — Prerequisites, macOS/Linux/Windows builds, `init`/`connect`, and the git rebuild hook.
2. [Getting Started](manual/getting-started.md) — First-run Pan Setup Wizard, adding SemVer/Jira projects, and Recommended Auto-map.
3. [Overview & Sidebar](manual/overview-and-sidebar.md) — Command center, prompt-size stats, project/shepherd tree, Pan card, and harness switcher bar.
4. [Roadmap (SemVer & Jira)](manual/roadmap.md) — Right panel, `+ New idea`, `Plan`, `Start`, RFC 2119 + GWT ready gate, and Jira Epics/Stories.
5. [Delivery, Step Config, Skill Audit & Risk Warnings](manual/delivery-and-steps.md) — LifecycleRail, 7-stage diagram, per-step skills & confirmation diff, Discuss with Pan, experimental Skill Audit, and Start Risk Warnings.
6. [Delivery Modes](manual/delivery-modes.md) — Pipeline, Multi-Harness, Single-Harness, recovery/takeover, and customizing display labels.
7. [Asks, Themes & Keyboard Shortcuts](manual/asks-and-themes.md) — Structured agent decision cards, Dark/Cloud 9/Dawn themes, and shortcuts.
8. [CLI Reference](manual/cli-reference.md) — Complete reference of every user-facing `arcadery` subcommand.
9. [Troubleshooting](manual/troubleshooting.md) — Mod errors, stuck planning marks, rebuild hook, harness limits, Windows, and safe rollbacks.
10. [Standards, RFCs & Research Sources](manual/standards-and-sources.md) — What the helper enforces, what each badge and CI job proves, and research sources.

## Walkthrough Guides

1. [First-Run Setup with Pan](guides/first-run-setup.md) — First-run Overview CTA and Pan's Setup Wizard.
2. [Auto-map My Skills (Recommended)](guides/automap-skills.md) — Mandatory disclosure, bounded 5-pass hardening loop, and mapped Step Config.
3. [Planning and Starting a Version or Jira Story](guides/plan-and-start-version.md) — SemVer and Jira Roadmap panels, `Plan`, and `StartBox`.
4. [Step Config, Skill Audit & Start Risk Warnings](guides/step-config-and-risks.md) — Per-step skill configuration, confirmation diff, Skill Audit, and risk acknowledgments.
5. [Answering Agent Asks](guides/answering-asks.md) — Inline Overview Ask forms and Ask overlay dialogs.
6. [Following a Run, Customizing Modes & Shipping](guides/shipping-a-version.md) — Live Delivery tracking, Mode Labels settings, and SemVer/Jira closing.
