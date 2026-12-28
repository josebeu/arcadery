# Angles

Give each reviewer only its own. The questions are a start, not a list to tick off.

## Always

**Spec and correctness.** Take each spec's `proof` and follow it through the code. What was asked and is
missing, half done, or only looks done? What was added that nobody asked for?

**Breaker.** Make it fail. Empty, huge, odd or repeated input. Two at once. The wrong order. Stopped halfway.
No network, a slow or wrong answer from outside. An old answer arriving after sign-in, sign-out or a newer request. Which assumption does the code never check, and what happens then?

**Regression.** Start from what changed and find everything that uses it, also by name or text. Old data, old
links, saved settings. What worked before and works differently now?

**Proof.** Would the tests fail if the code were wrong? Break the code on purpose in a scratch copy and see.
Tests that check themselves, skip quietly or aren't run by CI count as missing. So do tests that would fail on
another date or after new data: run them with the clock moved forward.

## When the change touches it

**Security and privacy** (sign-in, permissions, input, secrets, personal data). Who can reach this, and whose
data? Can someone see or change what isn't theirs? What ends up in logs, links and error messages?
Where can a link or redirect built from input send someone off the site? Is untrusted input cleaned once, at the edge? Reason from
the code and made-up data; never probe a live system.

**Data and migrations** (database, stored files, formats). What happens to what is already there? Halfway
through? Can it be undone? Does the old version still work while the new one goes out?

**Experience** (anything people see). Use it: keyboard only, a small screen, loading, empty and error states.
Is the language right, and does it say what to do next?
Text people see, added or changed: one reviewer runs the `humanizer` skill on it.

**Truth** (content, search, analysis). Does each claim follow from its source? Right date, place and version?
What does it say when it doesn't know?

**Links and references** (docs, README, markdown, HTML/SVG, UI links, external URLs). Does every relative
file, image, and anchor link resolve to a tracked target, with no stale or renamed paths? Does every added
or changed external URL reach the real destination (no 404s, typos in org/repo names, or wrong domains)?
Verify live or via web search when available; if the sandbox blocks network access, cross-check against
canonical repo files and report unchecked external URLs explicitly rather than passing them silently.

**Speed and reliability** (queries, loops, outside services, background work). What grows with use? What has no
time limit? What repeats an action when it retries?

**Simplicity** (large changes, new structure). What can be deleted? What does the project already have? Does it
follow the project's written rules? Taste is not a finding.
