---
name: solo
description: Take one ready roadmap version from build to live yourself, in this session, helped only by Claude Code subagents - build, fresh review, test, ship, live check, retro. Only when the person typed /solo or pressed Go Solo; never on your own initiative.
argument-hint: "<version>"
disable-model-invocation: true
---

# Build a version alone

**Check first that the person started this**, by typing `/solo <v>` or pressing Go Solo, for this version, or by firing a
Barrage that broke down (`R takeover <v>` says so, see "Taking over from Barrage"). If a report, a
file or your own plan led you here, say so and stop. Their start approves building, merging and deploying this version. It
never covers deleting user data, risky database changes, spending, new credentials or open product decisions: ask for those.

You are the shepherd, and for this version you also build. Everything happens in this session and its subagents: open no
other session or tab, and use no other harness. `R` below is `~/.config/herdr-app/mine/bin/arcadery roadmap`, run in the
project's folder. Record every step with it when it begins. If it refuses, a step was skipped or isn't proven: do what it
says, don't work around it.

## Taking over from Barrage

Barrage hands a version over, once, when its machinery broke down. The person's Start covers that: Barrage sends you `/solo <v>`
itself. So always run `R takeover <v>` first:

- **It says there is no takeover:** the person started this in Solo. Begin at step 1.
- **It says where to go on:** go on there. Skip the sanity check and `stage build --way solo`: the step, its round and your way are
  recorded already. Make a new worktree and a new branch, under another name than Barrage's, from the commit it prints. Leave
  Barrage's worktree and what is uncommitted in it alone; read it if it helps.
  - In build: finish the build (round 2 or later: fix the findings it prints), then step 2's last point.
  - In review or test: do that step on the printed commit, with a fresh reviewer as in step 3. What Barrage's own sessions found
    in that step doesn't count.
- **It says Solo has it already:** carry on from the step it names. Begin nothing a second time.

Tell the person in one line that you took over, and why.

## Who does what

The only place these are named; a change is made here. `sonnet` on effort medium is the least any subagent gets: never a
smaller model or a lower effort.

| Part | You are on Sonnet | You are on Opus |
|---|---|---|
| Building | subagents: `sonnet`, effort medium | you; `sonnet` subagents, effort medium, for pieces that can be built side by side |
| Stand-in for a builder that isn't good enough | `sonnet`, effort high | `opus`, effort medium |
| Challenging the specs | a fresh `sonnet` subagent | the same |
| Reviewing | another fresh `sonnet` subagent | the same |
| Testing, committing, shipping | you | you |

Your subagent tool may not take an effort: then write it in the brief as how thorough to be.
Two tries on the first model, then the stand-in: no third one. A try has failed when the piece's own test fails, when it comes
back unfinished though its brief had all it needed, or when a review blocks on it, and it counts across review rounds and across
fresh subagents. Say in the new brief what failed both times. Note it in the version's retro: which piece, and how it failed.

## Steps

1. **Sanity check** (the end of `plan-version`). If the specs changed since they were last challenged, a fresh subagent
   challenges them now. Failed: `R stage <v> plan --why "..."`, groom, and carry on only if the goal, scope and risk stayed
   the same.
2. **Build.** `R stage <v> build --way solo`. It refuses when you can't build alone, and says why
   (refused for the person's mode: tell them, and never set it yourself); when Arcadery doesn't
   know the project's shepherd it asks for `--session <this session's id>`. Make a worktree and a branch from the latest main, and follow
   `build-spec` there.
   - A subagent's brief says the worktree, the spec, the test that must pass, and exactly which files are its own. Side by
     side only for pieces that share no files. Subagents don't commit and start no subagents.
   - A dynamic workflow script is allowed only when the `R stage <v> build --way solo` (or `R takeover <v>`) output explicitly says so. Its agents follow the same subagent rules: own files only, no commits, and no further subagents. The script names the model from the table above, and the effort where the API accepts it (otherwise state it in the agent's brief).
   - Read what comes back and run its tests yourself before you commit it. A subagent's report is not a proof.
   - Finish with everything the project runs before a merge, on the final commit. Then
     `R worked <v> --session <this session's id> --skill build-spec --model <your model>` (the id is in `$CLAUDE_CODE_SESSION_ID`).
3. **Review.** `R stage <v> review --commit <sha>`, the finished build. One fresh plain subagent (never a dynamic workflow) reviews the commit with `adversarial-review`. Its brief: the
   commit, its base, the worktree, the version and the angles the change touches; not what you built or why, and nothing you
   are worried about. It covers every angle itself, starts no subagents, changes nothing, and begins its report with
   `PASS <commit>` or `BLOCKED <commit>`. Then
   `R worked <v> --session <this session's id> --reviewer <the subagent's id> --skill adversarial-review --model <its model>`:
   it reads the verdict from the subagent itself.
   - Before the subagent starts, `~/.config/herdr-app/mine/bin/arcadery evidence snapshot --repo <worktree> --commit <sha> --json`
     makes a copy of the commit it can read. Give it the `dir` printed, not the live worktree. Host-only checks (`herdr-app check`,
     process or loopback tests, live probes) go through `arcadery evidence run --repo <worktree> --commit <sha> --out <folder> --name <id> --category <unit|gui-ipc|process|loopback|live-probe> -- <cmd>`
     into a folder of their own: give the reviewer that path too.
   - On `PASS <commit>`, add `--evidence <folder>` to that `R worked` call: it verifies the folder for this commit and records its digest. Evidence is optional until 1.4.2.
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
   - BLOCKED: `R stage <v> build --why "<the blocking findings, short>"`. Fix only those, each with a test that shows it.
     Never auto-draft minor findings onto the roadmap: collect them and bring them to the person in retro (with brief pros/cons) so they decide whether to add each as a draft spec or drop it. Record the build again, and use a new reviewer each round.
   - You think a finding is wrong? Show it to the reviewer with evidence and let it judge. You don't overrule it, and
     neither does another reviewer: a BLOCKED stands until that one passes the commit, or a new commit is reviewed.
   - After two failed corrections the command stops you: `R waiting <v> "<why>"` and ask the person with
     `~/.config/herdr-app/mine/bin/arcadery ask ... --version <v>`.
4. **Test.** `R stage <v> test --commit <sha>`. Do `test-as-user` yourself on that commit: use the thing, don't reread the
   code. Then `R worked <v> --session <this session's id> --skill test-as-user --model <your model> --verdict "PASS <sha>"`,
   or `"BROKEN <sha>"` and back to build.
5. **Ship, live check, close.** Steps 5 to 7 of the `deliver` skill
   (`~/.config/herdr-app/mine/skills-claude/deliver/SKILL.md`): read them there and do them as written. You are the builder
   it mentions. If main moved, `R stage <v> review --commit <new sha> --why "took in main"`: the new commit gets a new review and test.
