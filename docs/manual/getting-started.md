# Getting Started

Once Arcadery is installed and connected, **Pan** — Arcadery's always-on head session — guides you through onboarding your first project and mapping your existing skills.

## First-Run Pan Setup Wizard

When Arcadery detects zero configured project shepherds (`arcadery setup-status --json` reports `needsSetup: true`), the **Overview** screen displays a prominent **Setup Wizard** card.

You can also open the Setup Wizard at any time from **Pan's header** (`Setup Wizard` button) to add more projects later.

### Adding a Project (SemVer or Jira)

In the Setup Wizard (or from the CLI via `arcadery lead add`), choose:

- **Project name** and **folder path** (your local git repository).
- **Shepherd ID & name** (the project's dedicated orchestrating agent, stored under `mine/leads/<id>/`).
- **Roadmap kind:**
  - **SemVer (`semver`)** — Versioned releases (`1.0.0`, `1.1.0`, ...) closed with git tags and `CHANGELOG.md`.
  - **Jira (`jira`)** — Epics, Stories (`KEY-123`), and nested specs using `story/<KEY>` branches and PR-based closing.
- **Optional defaults:** MCP config policy (`none`, `keep`, or a file path), preferred model, and effort level.

Adding a project creates `mine/leads/<id>/lead.json`, `ROLE.md`, and `MEMORY.md` using zero symlinks, and initializes a starter `roadmap.json` in the project folder only if one does not already exist.

CLI equivalent:

```sh
arcadery lead add acme --project "Acme App" --folder /path/to/acme --name Acme --kind semver
```

## Recommended: Auto-map My Skills

Both the **Setup Wizard** and the **Delivery Step Configuration** dialog include an **Auto-map my skills** action marked with a **Recommended** badge.

Auto-map discovers your project, company, and global `SKILL.md` files, maps them to Arcadery's workflow steps, and hardens deterministic guardrails without ever editing your original skill files.

### Mandatory Disclosure Before Starting

Before Auto-map opens anything or writes any configuration, Arcadery displays a plain-English disclosure explaining that:

- Pan will open a separate isolated Arcadery preview window.
- Your screen will move briefly while Pan tests, adjusts guardrails, and re-tests your mapped skills.
- You should avoid clicking inside the preview window while it runs.
- Your original `SKILL.md` files are never modified.

Auto-map only begins after you explicitly confirm.

### Bounded Hardening Loop & Instant Cancel

- Auto-map runs a bounded loop of at most **5 passes**, stopping early once it achieves **2 consecutive clean passes** (`Pass X/5: Auditing -> Adjusting -> Re-testing`).
- Clicking **Stop / Cancel** (or running `arcadery automap-cancel --folder <dir>`) stops the loop immediately and rolls back any uncommitted temporary step config changes cleanly.

## Next Steps

- Explore the workspace layout in [Overview & Sidebar](overview-and-sidebar.md).
- Learn how to draft, plan, and start versions in [Roadmap](roadmap.md).
- See step-by-step screenshots in the [First-Run Setup Guide](../guides/first-run-setup.md) and [Auto-map Skills Guide](../guides/automap-skills.md).
