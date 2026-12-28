# Walkthrough: Following a Run, Customizing Modes & Shipping

Track a running version live across **Build -> Review -> Test -> Ship -> Live -> Retro**, customize delivery mode display names, and close cleanly via SemVer tag + `CHANGELOG.md` or Jira merged PR.

![Following a running version and customizing mode labels](../media/shipping-a-version.webp)

## Step 1: Follow Live Stage Progress in Delivery

Once started, **Delivery** highlights the active stage (`Review`), shows recorded round counts and per-step token totals from completed stages (`Build`), and displays live runner controls (**Stop** / **Continue** / **Dismiss** for Pipeline runs).

![Delivery running version with recorded history and controls](../media/shipping-delivery.png)

## Step 2: Customize Delivery Mode Display Names Anytime

Click **Mode names** in the sidebar footer, click the edit control on the Delivery mode banner, or **right-click** any mode label (**Pipeline**, **Multi-Harness**, **Single-Harness**) to rename or reset display labels without changing underlying `roadmap.json` slugs (`barrage`, `flock`, `solo`).

![Mode Labels settings modal](../media/shipping-modes.png)

## Step 3: Ship, Verify Live & Close

1. After **Review** and **Test** pass on the exact same commit, the shepherd merges the reviewed commit (`Ship`), adds human-readable release notes to `CHANGELOG.md`, tags `vX.Y.Z` (in SemVer mode), or merges the `story/<KEY>` PR (in Jira mode).
2. In **Live check**, each spec is verified against the running app/deployment; if anything breaks, rollback runs immediately (`arcadery roadmap rollback`).
3. Once verified live, specs are marked `complete`, `arcadery roadmap stage <version> retro` records the release (verifying the tag + `CHANGELOG.md` heading in SemVer mode, or merged PR/commit in Jira mode), and **Retro** closes the version and presents any minor findings or lessons for your keep-or-drop decision.

## Next Steps

- Explore all three delivery modes and recovery rules in [Delivery Modes](../manual/delivery-modes.md).
- Inspect every CLI subcommand in [CLI Reference](../manual/cli-reference.md).
