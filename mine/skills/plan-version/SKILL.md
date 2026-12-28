---
name: plan-version
description: Get the next roadmap version ready to build - groom it, have a fresh agent attack its specs, and bring it to the person for a yes. Use after a release's retro, or when the person asks what is next. Used by a project's shepherd.
argument-hint: "[version, else the next one]"
---

# Plan a version

```
draft specs ──► groom ──► challenge ──► ready ──► the person says yes
                  ▲           │
                  └── gaps ───┘
```

1. **Mark it** as being planned: run `~/.config/herdr-app/mine/bin/arcadery roadmap planning <version>`, so the Roadmap shows Planning and nobody can press Plan a second time.
2. **Groom** it with `groom-version`. Run `arcadery roadmap order`: does it need something from another version, and does
   that belong in here?
3. **Challenge**, always. Start one fresh subagent on a small/normal model of the harness you are on (Haiku on Claude, Helium Medium on Antigravity, `grok-4.7` or inherit on Grok Build — never Claude/Gemini/GPT on Grok). It reads only. Give it the specs and the code, not your reasoning, and this: "Find what
   would make a capable builder deliver the wrong thing: contradictions, claims nobody can check, missing
   failure cases, wrong statements about how the code works today, dependencies on other specs or versions that
   `after` doesn't name, things it changes that `touches` doesn't name, a suggested solution
   that won't work, a version that can't be rolled back alone. Quote the spec and show the evidence. If it is
   sound, say so."
4. **Close the gaps** yourself and have what changed challenged again. After two rounds, what is left is a
   question for the person.
5. `~/.config/herdr-app/mine/bin/arcadery roadmap ready <version>`. It refuses drafts, blocked specs, and specs missing structured multi-line Markdown (`>300` chars needs `>=2` newlines + headings/bullets), uppercase RFC 2119 / RFC 8174 keywords (`MUST`, `MUST NOT`, `SHOULD`, `MAY`), `Definition of Done` (or `dod`), uppercase `GIVEN`/`WHEN`/`THEN` in `proof`, `solution`, `risk`, or `touches`.
6. **Tell the person**, in a few lines: the goal, the specs, what it needs first, what moved or should be dropped, the risk, and
   any question: put those with `arcadery ask`, options and your recommendation included. They start it with the version's Start button in the Roadmap
   or Diagram view, or by typing `/deliver <version>` (`$deliver <version>` on Codex).

Being ready is not a yes. Never start building from here.

## Sanity check, when the person starts it

It may have been ready for a while, and the release before it changed the code. Before briefing anyone, check:

- **Still true:** what the specs say about the code and the app holds today.
- **Can be proven:** each `proof` can be carried out now, with what is there.
- **Nothing missing:** access, keys, decisions, and the specs it comes `after`. The command refuses a version
  whose needs haven't shipped; don't work around it.
- **Rolls back alone:** one concern, and undoing it leaves earlier versions working.

If anything fails: `arcadery roadmap stage <version> plan --why "<what>"`, and groom it at once. Challenge what
changed, mark it ready and carry on when the goal, scope and risk are what the person said yes to. If any of
those changed, ask again.
