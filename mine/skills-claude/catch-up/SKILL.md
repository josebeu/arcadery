---
name: catch-up
description: Get the person back into an old piece of work in 15 seconds, or say it is no longer needed. Use when they say "catch up" or "catch me up" about a version, spec, branch or pull request. For a project's shepherd or Pan. Reads and proposes; acts only on what is the shepherd's own.
---

# Catch up

The old work is usually a roadmap version or spec, sometimes a branch or pull request. `R` is
`~/.config/herdr-app/mine/bin/arcadery roadmap`, run in the project's folder.

## 1. Find where it stands

- `HANDOFF.md`, then `R` for the version: its stage, what it waits for, its specs.
- `~/.config/herdr-app/mine/bin/arcadery workflow status`: is a runner on it? Never start, stop or continue a runner.
- Git, after a fetch: is the branch merged or gone, how far has main moved, does its pull request still exist?
- Is it still needed: does the problem still exist on main, did another version already do it, does it still matter
  enough to take the person's attention?

## 2. Say which way it goes

**Drop**, only when the evidence is clear: say why in one line, then ask with `~/.config/herdr-app/mine/bin/arcadery ask` (dropping is the person's
"Drop" as best option, "Keep" as the other). Closing a pull request, deleting a branch or a worktree, and dropping a spec all
wait for their answer. Without asking you may only close the sessions you started yourself, by their terminal id.

**Continue**, when it is still needed or the call is close: read what changed on main since it branched for
things that no longer fit (APIs, rules, moved or deleted files). A clean rebase does not prove it still fits. Don't
rebase or push yourself: that is the builder's, inside the version's steps (`deliver`, step 5). If the version is
ready, starting it is the person's Start.

## 3. Tell the person, in 15 seconds

Plain words, no commit logs:

- **What this is:** one sentence on the problem and why it still matters.
- **Where it's at:** the version and its stage, the pull request if any, what is built, what main changed under it.
- **What's left:** one to three bullets.
- **Next step:** one action or one decision, your recommendation first.
