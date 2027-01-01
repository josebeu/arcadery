---
name: groom-version
description: Groom a roadmap version - turn its draft specs into provable ones, cut it so it can ship and roll back on its own, or move and drop what doesn't belong. Use for the next two versions, after a release, or when a version was flagged. For a project's shepherd.
argument-hint: "[version, else the next two]"
---

# Groom a version

The next two versions, so one is always ready while another is built. Further out, drafts stay rough. If the
version is `flagged`, start from what it says.

## Changing priorities

Version numbers are places in a queue, not names: they never move. To bring something forward or push it back,
move its specs (`~/.config/herdr-app/mine/bin/arcadery roadmap move <id> <version>`) into the version at the place it should take, then rewrite
that version's `name` and `goal` for what it now holds, and groom it again. Never renumber versions or reorder them
by hand: the count of moves, the history and what the person said yes to all hang on the number. A version left
empty is removed.

## Each spec

Decide one of: **keep**; **move** (`~/.config/herdr-app/mine/bin/arcadery roadmap move <id> <version>`, which says
when it has been put off twice: then suggest dropping it); **split** when it has more than one outcome; or
**drop**, which only the person decides.

A kept spec has, in `roadmap.json`, in plain words and half a page at most:

| Field | Says |
|---|---|
| `title` | The outcome |
| `description` | Structured multi-line Markdown (never a single-paragraph blob >300 chars): `Requirements (RFC 2119 / RFC 8174):` with bulleted/numbered uppercase `MUST`, `MUST NOT`, `SHOULD`, `SHOULD NOT`, `MAY` clauses, plus a `Definition of Done:` section (or non-empty `dod` array). Check facts in the code or app; don't assume |
| `proof` | Verifiable scenarios using uppercase `GIVEN`, `WHEN`, and `THEN` clauses describing what someone does and what they see. "Works well" proves nothing |
| `excluded` | What it leaves alone, where someone could think otherwise |
| `solution` | A short suggestion: the approach and what to reuse. The builder may do better, and says so |
| `risk` | `small`, `normal` or `high` (sign-in, personal data, payments, migrations, deleting) |
| `after` | Ids of specs that must land first, in this version or another. Only what it truly can't work without |
| `touches` | What it changes: files or folders, and shared things by exactly these names where they apply: `database`, `sign-in`, `design` |

Two kinds of proof need more, or the review finds the gaps one round at a time:
- **A promise that holds everywhere** ("a member only ever sees their own data", "bad input never crashes"): the
  proof names every path that could break it, each call, screen and state (loading, failed, refused, signed out,
  an answer arriving late), not only the one that was noticed.
- **An open set** (what people write in their own words, any language, any file): a list of words or cases can't
  prove it. The spec stays `blocked` until the person picks the approach.

Before setting `status` to `pending`:
- Include concrete **Good vs Bad** examples in `description`.
- Leave zero unresolved placeholders (`TBD`, `TODO`, open questions).
- Specify exact CLI flags, defaults, exit codes, and JSON schemas so a cold reader cannot build two incompatible implementations.
- Chain same-version specs that edit the same files via `after`.

Then set `status` to `pending`, or `blocked` with its `blocker`.

## Where one version ends

Cut by risk and by concern, not by the number of specs. Ask what could go wrong, and what we would roll back.

- **Keep it buildable in one conversation.** A version whose proofs need real sessions on more than one harness,
  or several end-to-end runs, is too much for one builder's context: cut it smaller, and leave
  those proofs to the test step.

- **One concern each.** Things that would be rolled back for different reasons go in different versions.
- **Build up in safe steps.** Something may ship before anything uses it: first the endpoint, in the next
  version the screen that calls it. Rolling back the screen leaves the endpoint there, unused and harmless.
- **Every version works alone**, and rolling it back leaves everything before it working. If that isn't true,
  move the cut.
- **Changing what exists:** add the new beside the old, move everything over, remove the old. Three versions
  when each step carries risk.
- **What isn't used yet is still live.** It needs the same protection, and a `proof` that uses it directly. Name
  the version that will use it, so it doesn't stay forever.
- **The riskiest unknown goes first**, in the smallest version that settles it.
- The number: a fix is a patch, something new is a minor, breaking how people use it is a major.

## Versions that need each other

Never write "needs 1.4.0" by hand: `~/.config/herdr-app/mine/bin/arcadery roadmap order` works it out from `after`, and shows which versions change
the same things. The command refuses to start building a version before what it needs has shipped, and the Roadmap shows it.

For each version something waits for, decide whether to **move what is needed into the version that needs it**:

| Move it in when all of these hold | Keep it apart, flagged, when any of these holds |
|---|---|
| Only that version needs it | Several versions need it |
| It is worth nothing to anyone alone | It is useful or can be proven alone |
| You would roll both back together | It is `high` risk, or a migration: ship it first and let it settle |
| The version stays small enough to review well | It belongs to another concern |

Move only the specs that are needed, not their whole version. Try a third way first: can the spec be
rewritten so it needs nothing? A dependency you can remove beats one you manage.

**Side by side:** two versions may be built at the same time only when neither needs the other and `order` says
they change nothing in common. "Can't tell" means no. Two kinds never go side by side: two that change the
database, and anything beside a `high` risk version.

## What to ask the person

Facts are yours to find. Ask only what they alone can settle: what it should be, what it may cost, what risk is
fine. All in one round, each with options and the one you recommend, through
`~/.config/herdr-app/mine/bin/arcadery ask` (run it alone to see how): they pick with a click and it works
for a version that hasn't begun.

Finish with `~/.config/herdr-app/mine/bin/arcadery roadmap check`. Ids never change, even when a spec moves.
