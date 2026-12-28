# Walkthrough: First-Run Setup with Pan

This walkthrough shows how to go from a fresh Arcadery install to your first configured project using **Pan's Setup Wizard**.

![First-run Setup Wizard walkthrough](../media/first-run-setup.webp)

## Step 1: Open Overview on First Run

When Arcadery starts with zero configured project shepherds, **Overview** greets you with Pan's **Setup Wizard** card alongside the recommended **Auto-map my skills** action.

![Overview first-run Setup Wizard card](../media/first-run-overview.png)

## Step 2: Launch the Setup Wizard

Click **Setup Wizard** on Overview (or anytime later from **Pan's header**) to open the guided project onboarding dialog:

1. Enter your **project name** and **repository folder**.
2. Name the project's **shepherd** (for example, `acme`).
3. Pick **SemVer** (`1.0.0`, tags + `CHANGELOG.md`) or **Jira** (Epics, Stories, `story/<KEY>` branches + PR close).
4. Optionally pick default MCP policy, model, and effort, then click **Create**.

![Pan Setup Wizard dialog](../media/first-run-wizard.png)

Arcadery scaffolds `mine/leads/<id>/{lead.json,ROLE.md,MEMORY.md}` and initializes a starter `roadmap.json` in your repository (only if one does not already exist) using zero symlinks.

## Next Steps

- Map your existing skills with [Auto-map My Skills](automap-skills.md).
- Read the full setup reference in [Getting Started](../manual/getting-started.md).
