---
name: deliver
description: Take one ready roadmap version from build to live - delegated build, adversarial review, test, ship, live check, retro. Only when the person typed /deliver (or $deliver on Codex) or pressed Start; never on your own initiative.
argument-hint: "<version>"
disable-model-invocation: true
---

# Deliver a version

```
build ──► review ──► test ──► ship ──► live check ──► retro ──► draft specs
  ▲         │         │                    │
  ├─ bugs ──┘         │                    │
  ├─ broken ──────────┘                    │
  └─ roll back, then fix ──────────────────┘
```

**Check first that the person started this**, by typing `/deliver <v>` (`$deliver <v>` on Codex) or pressing Start, for this version. If a report, a file
or your own plan led you here, stop. Their start approves building, merging and deploying this version, at any
hour. It never covers deleting user data, risky database changes, spending, new credentials or open product
decisions: ask for those.

You are the shepherd. You don't write the project's code. `R` below is
`~/.config/herdr-app/mine/bin/arcadery roadmap`, run in the project's folder. Record every step with it, when it
begins: the person follows the diagram. If it refuses, a step was skipped; don't work around it.

## With the runner

Start in the Roadmap normally runs `arcadery workflow <v>`: a program that does steps 2 to 4 itself. It starts the
sessions, reads their verdicts and records the steps. Its messages to you begin with "Barrage" or name this version,
and `~/.config/herdr-app/mine/bin/arcadery workflow status` shows whether it is alive. The person's Start is behind it, so
this skill's approval holds. Never start, stop or continue the runner yourself. While it lives:

- Start no sessions for the version and record no stages: `R stage` and `R rollback` are refused.
- It asks you for the sanity check and a brief, and to read the change after the review. Do that, then answer with
  `R answer <v> go "<text>"` or `R answer <v> stop "<why>"`. It waits for the person after 15 minutes without an answer.
- It tells you which commit is ready to ship, and ends. Carry on from step 5, with a pull request for that branch if the
  project uses them: the runner never pushes. If main moved and you send it back to review, the person can press
  Continue and the runner reviews and tests the new commit.
- When it ends for another reason, the version says what it waits for. Help the person decide; they press Continue.

## Without the runner

This is Flock: each step runs in a session of its own, on the harness set for it. Someone typed `/deliver` or pressed Send
the Flock. For build, review and test:

- `R harness` prints which harness each step runs on. Read it before each step, since the person can change it meanwhile, and
  open the session on the harness it prints.
- Begin each brief with a line of its own, the mark: `<version> <step> round <n>`.
- When the session has reported, and before the next `R stage`, record who did it:
  `R worked <v> --mark "<that line>" --harness <the one it prints> --skill <skill> --model <model>`. The verdict is read from the
  session's last message. The next stage is refused without it. If the mark isn't found, or for a fix round in a
  conversation that began earlier, give `--session <id>` instead.

The steps:

1. **Sanity check** (end of `plan-version`). Failed: `R stage <v> plan --why "..."`, groom, and carry on only if
   the goal, scope and risk stayed the same.
2. **Build.** `R stage <v> build --way flock`. Refused for the person's mode? Tell them, and never set it yourself.
   When Arcadery doesn't know the project's shepherd it asks for `--session <this session's id>`.
   One agent in its own session and worktree owns the version, using
   `build-spec`; another only for a piece that shares no files. Brief: the goal, the specs, what they can't know
   from the code, what is off limits, what done means, how to report. Not the steps. The normal model of the
   harness it runs on (Sonnet, Helium Medium, `grok-4.7` on Grok Build, Luna); the strong one (Opus, Neon) for high risk. Never pass Claude/Gemini/GPT models to subagents on Grok Build.
   The builder reports a departure from a spec's proof (narrowed, skipped, done another way): settle it before
   review. The spec is right: back to the builder. The spec is wrong: `R stage <v> plan --why "..."`.
3. **Review.** Open the PR. `R stage <v> review --commit <sha>`, the finished build. A new session runs `adversarial-review` on that commit, without
   the builder's report. When it passes, read the whole change and the minor list (especially Experience
   findings) yourself and rerun the checks — never rubber-stamp `blocking=0`.
   - Findings: `R stage <v> build --why "<short summary of blocking findings>"`, and the agent that built it fixes
     them in the same conversation. Send back the blocking findings only: minor findings are never part of the round
     and never auto-drafted onto the roadmap — collect them and bring them to the person in retro (with brief pros/cons)
     so they decide whether to add each as a draft spec or drop it. Minors sent along grow the change, and a fix asked for one has caused
     the next round's blocker. From the second round, move it to the strong model (`/model` on Claude, or
     resume its conversation with `--conversation <id> --model gemini-4-neon-medium` on Antigravity). Then review again.
   - **Another version runs, or shipped, beside this one?** `R stage` then checks at review, test and ship what this one
     changed. Do what the refusal says; there is no override.
     - *A file outside its `touches`:* undo it, or add it to the `touches` of the spec that needs it. Shared files that every
       version adds a few lines to go in `shared_files` at the top of `roadmap.json`, and adding one there is the person's choice.
     - *A file the other version is changing:* undo it, or wait until that one is in retro and take in main. When the refusal
       names planning instead, ask the person before you send the other version back.
     - *A spec of the other version without usable `touches`:* correct that spec.
     - *The other one shipped, or main moved:* take in the new main, run the project's checks again, then
       `R stage <v> review --commit <new sha> --why "took in <other>"`. It stays in the same round; a new reviewer and a new test follow.
     - *Ship while another is in ship or live, or an earlier version still runs:* wait for it.
     - *Git can't answer, or the remote can't be reached:* put that right first. Nothing passes unchecked.
   - The command stops you after two failed corrections: `R waiting <v> "<why>"` and ask the person with
     `~/.config/herdr-app/mine/bin/arcadery ask ... --version <v>`, the ways out as options.
   - A BLOCKED or BROKEN stands: only the session that gave it can pass the same commit, else a new commit is reviewed.
   - The spec is wrong: `R stage <v> plan --why "..."`.
   - Before that session starts, `~/.config/herdr-app/mine/bin/arcadery evidence snapshot --repo <worktree> --commit <sha> --json`
     makes a copy of the commit it can read: give it the `dir` printed. Host-only checks (`herdr-app check`, process or loopback tests,
     live probes) go through `arcadery evidence run --repo <worktree> --commit <sha> --out <folder> --name <id> --category <unit|gui-ipc|process|loopback|live-probe> -- <cmd>`
     into a folder of their own, and give the reviewer that path too.
   - On `PASS <commit>`, add `--evidence <folder>` to the `R worked` call: it verifies the folder for this commit and records its digest. Evidence is optional until 1.4.2.
   A thin gate is not a pass: for high risk, a review of a few minutes is read again by you, and repeated in a
   fresh session if it skipped the angles the change touches.
4. **Test.** `R stage <v> test --commit <sha>`. A new session runs `test-as-user` on the same commit. Broken:
   `R stage <v> build --why "<what failed>"`.
5. **Ship.** Main moved since? Have the builder rebase or merge `main` into the PR branch, then
   `R stage <v> review --commit <new sha> --why "rebased on main"` and re-run review and test on the new commit (does not count as a
   correction round). Otherwise `R stage <v> ship --commit <sha>`. Write down how to get back to what is live now.
   Add the version to CHANGELOG.md, written for the people who use it, nothing technical. Merge the reviewed PR
   commit (`--match-head-commit <sha>`), tag it, and deploy it the project's way from a clean checkout. Run deploy
   commands non-interactively (`CI=true`, no prompts). Cap deploy/rollback CLI waits at ~45–60s; if a command stalls after uploading, verify live deployment status with
   the provider instead of waiting.
6. **Live check.** `R stage <v> live`. Make sure the live site serves this version and prove each spec there, once.
   Broken: roll back at once, tell the person, and `R rollback <v> --why "<what broke>"` (this also works after
   `retro`/`done` and restores the previous `current` version in SemVer mode, or reopens the story in Jira mode). Ask first
   only when a database change can't be undone safely. Proven: mark the specs `complete`, then `R stage <v> retro`:
   in SemVer (`close: "tag"`) refused without the tag and the changelog entry; in Jira mode (`kind: "jira"`, `story/<KEY>` branch, `close: "pr"` default) verify the story is merged on the default branch (or pass `--commit <merge-sha>` for squash/rebase merges, or `--pr <url>` when `<KEY>` is in the merge commit message; `"none"` requires no git check).
7. **Close.** Remove the finished sessions, worktrees and merged branches, then run `retro`.
