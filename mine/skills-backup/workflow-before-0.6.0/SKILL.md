---
name: workflow
description: Take a version or goal from plan to live in production - plan, delegated execution, independent review, own review, fixes, ship, validate. Run only when the user types /workflow.
argument-hint: "<version or goal>"
disable-model-invocation: true
---

# Plan, execute, review, ship

Scope: $ARGUMENTS. If empty, take the next `planned` version in `roadmap.json`; if there is none, ask.

Typing `/workflow` approves merging the reviewed PR and deploying it to production for this scope only.
Still stop and ask for: spending, deleting user data, destructive migrations, new credentials or
dependencies, and open product decisions.

You orchestrate. You do not write the project's code yourself. Follow the project's CLAUDE.md and your
saved notes (which models to use, how to merge).

1. **Plan.** Read the specs and the code they touch. For each spec write what done means and how it is
   proven. Split the work so no two sessions touch the same files. Check quota. Show the plan, then carry on.
2. **Execute.** One new agent session per piece of work, each in its own git worktree from the latest
   `origin/main`. A brief states goal, folder, what is off limits, what done means, and how to report.
   Mark specs `in_progress`.
3. **Delegated review.** Open a PR. A new session that did not write the code reviews and tests it,
   without seeing the coder's report.
4. **Own review.** Read the full diff and rerun the checks yourself. Do not rely on either report.
5. **Fix.** Send every blocking finding to a coder session, then repeat 3 and 4 on the new head. After two
   failed correction rounds, stop and report. Record non-blocking findings, do not loop on them.
6. **Ship.** Required checks green, head unchanged since review, and `origin/main` not moved (else re-review).
   Merge the PR. Note the current production deployment for rollback. Deploy from a clean worktree at the
   exact merged commit. Add the changelog entry, tag and release as the project does.
7. **Validate production.** Prove the live site serves the new build and that each spec's behaviour is
   visible there. If a check fails, roll back and report.
8. **Close.** Update `roadmap.json` (`complete` only for what you verified), remove finished sessions,
   worktrees and merged branches, and report: what shipped, what was verified, what is left.
