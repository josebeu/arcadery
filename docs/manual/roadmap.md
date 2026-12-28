# Roadmap (SemVer & Jira)

The right-hand panel hosts **Roadmap**, **Files**, and **Changes** (selectable in the panel header, with a fold button that collapses the panel to a narrow `52px` icon strip so it is always one click away).

## Roadmap Panel Sections

Every project keeps a `roadmap.json` file at its root (Arcadery's own roadmap lives at `mine/pan/roadmap.json`). The Roadmap panel groups versions into:

- **Now:** The version currently running through delivery stages.
- **Next:** The immediate upcoming version.
- **Later:** Future planned or proposed versions in strict queue order.
- **Shipped:** Collapsible archive of released versions.

## Buttons & Actions

- **`+ New idea`:** Opens an inline composer that drafts a new spec onto the roadmap (`arcadery roadmap draft`). In Jira mode, includes a Story picker.
- **`Plan` / `Re-plan`:** Available on unstarted draft versions (the Next version, or any expanded Later version). Clicking **Plan** sends `/plan-version <version>` to the project's shepherd via `arcadery roadmap plan-send` without building any code.
  - While sending, the button shows **Sending** (with a plain-English hold note and a **Cancel** button if the shepherd's chat has unsent text).
  - Once received, the button switches to **Planning** and cannot be pressed twice. Stale planning marks clear automatically if the shepherd stops working on it.
- **`Start`:** Appears once the version is marked **ready**, has no unshipped dependencies, and no other version is running in that project. Clicking **Start** opens the shared confirmation box (`StartBox`) where you confirm delivery mode and approve building, merging, and deploying.

## Structured Specs & Ready Gate

Before `arcadery roadmap ready <version>` marks a version ready to start, it enforces that every open spec has:

- **Structured Markdown `description`** (multi-line headings/bullets when >300 chars) containing uppercase **RFC 2119 / RFC 8174** keywords (`MUST`, `MUST NOT`, `SHOULD`, `SHOULD NOT`, `MAY`).
- **Definition of Done** (either a `Definition of Done:` section in `description` or a `dod` list).
- **Verifiable `proof`** using uppercase **GIVEN**, **WHEN**, and **THEN** acceptance scenarios.
- **`solution`**, **`risk`** (`small`, `normal`, or `high`), **`touches`** (files, folders, or shared areas), and **`after`** (spec IDs that must ship first).

`arcadery roadmap order` computes cross-version dependencies automatically from `after` and flags versions that modify overlapping paths so nothing starts out of order.

## Opt-In Jira Mode

Projects that track work in Jira can set `"kind": "jira"` in `roadmap.json` (with `"close": "pr"` as default, or `"tag"` / `"none"`):

- **Epics & Stories:** Open stories are grouped under collapsible **Epics**, with clickable **Open in Jira** links on epics and stories that carry a `url`.
- **Story Keys & Priority Order:** Entries in `versions` use Jira keys (such as `DEMO-42`) ordered by priority rather than SemVer numbers.
- **Breadcrumbs & Branches:** Delivery and the top rail display Epic breadcrumbs, automated branches follow `story/<KEY>`, and closing a story verifies the merged PR/commit on the default branch instead of requiring a git tag or `CHANGELOG.md` heading.

## Related Pages

- [Delivery & Step Configuration](delivery-and-steps.md)
- [Delivery Modes](delivery-modes.md)
- [Walkthrough: Planning and Starting a Version or Jira Story](../guides/plan-and-start-version.md)
