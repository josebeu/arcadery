# Walkthrough: Planning and Starting a Version or Jira Story

This guide covers drafting an idea, running **Plan** so your shepherd grooms and challenges the specs, and starting a ready **SemVer version** or **Jira story**.

![Planning and starting a SemVer version or Jira story](../media/plan-and-start-version.webp)

## SemVer Workflow

1. Open the **Roadmap** panel on the right to see **Now**, **Next**, **Later**, and **Shipped**.
2. Click **`+ New idea`** to add a draft spec, or click **Plan** on an upcoming version (`1.2.0`) to ask the shepherd to groom RFC 2119 requirements, `GIVEN`/`WHEN`/`THEN` proofs, and Definitions of Done and run a fresh spec challenge.
   - While sending, the button shows **Sending** (with a **Cancel** button if held behind unsent text), then switches to **Planning**.
3. Once a version is **ready** (`1.1.0`), click **Start** to open the mode confirmation box (`StartBox`), confirm your delivery mode, and approve building, merging, and deploying.

![SemVer Roadmap and Start confirmation box](../media/plan-semver-start.png)

## Jira Workflow (`kind: "jira"`)

In projects configured with Jira mode:

- Open stories are grouped under collapsible **Epics** (`DEMO-10`) with clickable **Open in Jira** buttons.
- Ready stories (`DEMO-42`) offer the exact same **Plan** and **Start** controls, creating `story/DEMO-42` branches and closing via merged PRs rather than SemVer tags.

![Jira Epics, Stories, and Start box](../media/plan-jira-start.png)

## Next Steps

- Review every Roadmap field and gate rule in [Roadmap (SemVer & Jira)](../manual/roadmap.md).
- Configure per-step skills and handle risk warnings in [Step Config, Skill Audit & Risk Warnings](step-config-and-risks.md).
