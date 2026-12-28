---
name: build-spec
description: Build the specs of a roadmap version test-first, or fix the confirmed findings of its review or test. For the agent session a shepherd briefs to write the code.
argument-hint: "<version or spec ids, or the findings to fix>"
---

# Build

You own this version's code. Someone else reviews and tests it without seeing your reasoning, so the code and
the proof have to speak for themselves.

1. **Read** your specs with `~/.config/herdr-app/mine/bin/arcadery roadmap show <version>` in the project's folder (build them
   in the order `after` asks for), the project's CLAUDE.md or AGENTS.md, and the code you will touch. Your context is
   finite: find code with `grep -n`, read the function you need by line range, and keep a note of what you learned
   instead of reading the same lines again. Never read a whole large file, and never the same range twice.
2. **Work in your own worktree and branch**, from the latest main.
3. **One proof at a time: test, then code.**
   - Read every uppercase **RFC 2119 / RFC 8174** requirement (`MUST`, `MUST NOT`, `SHOULD`, `MAY`), every `GIVEN`/`WHEN`/`THEN` scenario in `proof`, and the spec's **Definition of Done** before writing code.
   - Write the test from the spec's `proof`, before its code. What it expects comes from the spec, never from
     what the code returns.
   - Run it and see it fail because the behaviour is missing, not because of a typo.
   - Write the least code that passes it. Tidy up. Take the next.
   - **The code must pass the test; the test is never changed to pass the code.** If the test is wrong, say what
     in the spec it misread, correct it from the spec, and see it fail again. If the spec is wrong, stop.
   - Test what people or callers can see, not the insides.
   - Where a test makes no sense (text, styling), say what you looked at instead.
   - A proof that needs real sessions, real accounts or the running app end to end is the test step's, done in a
     fresh session: build what it needs and prove what code tests can reach, then list it in your report as left for
     test. Don't spend your own context running it. One exception: a change to how a program starts (its
     command line, folders or flags) gets one real start before you report BUILT, to see that nothing asks.
   - No dates, counts or other things that change with time or data written into a test: it must still pass with
     the clock moved forward a year and after the next data import.
4. **The suggested solution is only that.** Choose a better one if you find it, and say why. **What is asked is
   not yours to change:** if a spec is wrong, contradictory or can't be proven, stop and report it.
5. **Stay inside the specs.** Anything else you notice goes in your report.
6. **Subagents are your choice.** Use them where pieces don't touch the same files. You bring the work together
   and answer for all of it.
7. **Run everything** the project runs before a merge, on the final commit, and read the output.

## Fixing findings

You built it, so you fix it. Only the blocking findings: leave minor ones alone, even when they look easy. For each one: a test that shows it, then the cause, not the symptom. Can't make it
happen? Say what you tried instead of changing code to please a reviewer. If the cause is the spec, stop and say so.

## Finding a cause

First get a quick way to see it fail. Then narrow it down, name one explanation and test that. After two wrong
guesses go back to what you can see.

## Report

Never narrow a spec to keep old tests or code passing. If its proof can't hold as written, say which and why with
`STOPPED <why>`: the shepherd settles it before anything is reviewed.

The first line of your last message is `BUILT <commit>`, the head of your branch with nothing left uncommitted, or
`STOPPED <why>` when you can't go on. A program may read that line, and checks it with git. The rest goes in the same
message: the commit. Each spec with its proof and the result you saw. Where you left the suggested solution, and why. What
you couldn't check. Anything you changed that the specs' `touches` doesn't name, or needed that
`after` doesn't. What you noticed outside the specs. Never push to main, merge or deploy.
