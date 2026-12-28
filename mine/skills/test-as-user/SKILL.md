---
name: test-as-user
description: Use the running app the way a real person would and check a version's specs by what is seen, not by reading code. For the test stage after a review passes, or on the live site after a deploy.
argument-hint: "[version or spec ids] [address]"
---

# Test as a user

For a session that didn't write the code. Read the specs; don't read the code first, or you will test what it
does instead of what it should do.

Every version is tested, as much as it changes: a quick look for a text fix, the whole journey for a new screen.
You never fix anything: nobody would have reviewed it.

1. **Run the reviewed commit** the way the project does, or open the address you were given. Make sure it
   really is that version.
2. **Each spec:** verify every uppercase RFC 2119 / RFC 8174 `MUST`/`MUST NOT` requirement, every `GIVEN`/`WHEN`/`THEN` scenario in `proof`, and the spec's **Definition of Done** as a person would, by clicking and typing. Note what you saw.
3. **Then wander.** Arrive from somewhere unexpected. Go back, refresh, click twice, leave something empty, use a
   phone-sized window and the keyboard. Do the two or three everyday things next to what changed. For web, UI,
   or SSR/initial-HTML changes, check both **what a crawler sees** (raw non-JS HTML) and **what a person sees**
   (cold load / first paint before hydration settles, plus hydrated UI) — never only assert after hydration.
   Anything that depends on the date or the clock is also checked with the page arriving slowly, in pieces: a
   past event shown first and then corrected is a defect, even when a layout-shift score misses it.
   Don't delegate headless-browser checks to a sandboxed background subagent that can stall on interactive prompts.
   A few real paths in the browser, never a matrix of cases: those belong in unit or store-level tests.
   A browser window that isn't being painted (hidden, behind others) doesn't run smooth scrolling or animations, so an
   #anchor link can look broken there: check in a headless browser over its debug port, not in a background window,
   and don't trust a blank `--screenshot` from headless mode.
4. **No screen** (a script, an API, something nothing uses yet)? Use it the way its caller does.

Only made-up data. On the live site, only look: create, change or send nothing unless the person said so. No accounts made there:
prove signed-in screens from the code it serves and how it answers requests.

**Report**, short and in words. First line: `PASS <commit>` or `BROKEN <commit>`. Missing evidence is `BROKEN`,
never `PASS`. A script changed until it passes proves nothing: change only how it drives the app, never what it
expects to see, and say what you changed. Then for each spec what you did and what happened;
for each problem the steps to see it again; and what you couldn't test. Something you didn't see working hasn't passed.
