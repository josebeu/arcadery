---
name: retro
description: The last step of every release - learn from it, then look ahead and get the next versions ready. Also when a version got stuck. For a project's shepherd.
argument-hint: "[version just released]"
---

# Retro

Nothing went back, nothing broke and no check was rerun? First check that no `minor` Experience finding was actually visible to users
on cold load; if truly clean, looking back is one line.

## Look back

Why did work go back to build, or the live site roll back? Read the findings and what the sessions did, not
only their reports. Look for the cause, not for who did it. This costs little: read what is there; don't rerun or
retest the whole release to look back.

Also name each check that was rerun without a change to the code: how often, and why (a browser that didn't start, a
timeout, no machine). It is a lesson like the others.

A finding that already came up before is not a lesson to write down again: it is a check that is missing. For
each lesson, take the first of these that works, strongest first:

1. **Make it impossible in the code**, or **an automatic check** that fails when it happens again: a type, a lint
   rule with a message that says how to fix it, a CI test, an import boundary. Never silently auto-draft review
   minors or retro learnings onto the roadmap: bring each candidate to the person as a keep-or-drop decision (with
   brief pros/cons) so they decide whether to add it as a draft spec (`draft-spec`, blocking new cases first and
   cleaning up old ones after) or drop it. For soft anomalies where a primary source must decide, flag them for
   review instead of failing the build.
2. **A change to how versions are groomed, built, reviewed, tested or shipped:** it would happen in other projects
   too, so send it to Pan with its evidence (`hc send pan "..."`). Pan makes it a check in Arcadery's code where
   he can, and a line in a shared skill only when it can't be checked. Don't keep it as your own rule.
3. **What is true of this project alone** (its code, its tools, its people): your MEMORY.md, or a rule in the
   project's CLAUDE.md or AGENTS.md proposed to the person with `~/.config/herdr-app/mine/bin/arcadery ask`, naming the mistake it would have
   prevented and one rule to remove. They decide.

Every change to the workflow is a bet. Pan keeps them in `~/.config/herdr-app/mine/pan/workflow-changes.md`, each
with what it should improve. Each retro adds this release's numbers to the ones there it touches (rounds, findings
sent back, rollbacks, reverts); a change that hasn't helped after a few releases is fixed again or undone.

Don't change a shared skill yourself: it affects every project. Pan does.

Finish recording this release before planning the next one (so next-version planning tokens aren't billed to this
release's retro): `~/.config/herdr-app/mine/bin/arcadery roadmap stage <version> done`.

## Look ahead

| Release | Look at |
|---|---|
| Patch | The next version |
| Minor or major | Did this release do what its `goal` hoped? Then every future version: still worth it, right order (`~/.config/herdr-app/mine/bin/arcadery roadmap order`), rightly cut? |

Then run `plan-version` so the next two versions stay groomed (skip its separate message and fold the result into
your single message below).

## Tell the person

One short message: **shipped** (what is live), **learned** (what went back and why), **decisions** (any review
minors or retro learnings with brief pros/cons so the person can keep as draft specs or drop them), and **next**
(what moved, what to drop, and the version ready for their Start). Never start the next version yourself.

Look ahead between releases too: when a version is stuck after two corrections, when the person adds something
big or urgent, and when nothing has shipped for a week.
