# Spec review angles

Give each challenger only its own angle. Every finding must quote the spec text and cite concrete evidence — taste or vague skepticism is not a finding.

## Always

**Devil's Advocate ("Prove this is a bad idea").** Attack necessity and complexity. Is this solving a real recurring pain or over-engineering? What already exists in the repo that covers most of it? What is the maintenance, token, or UX tax? Propose a concrete simpler alternative or show why the cost outweighs the benefit.

**Product Fit & Placement ("Where does this live in the product?").** Challenge architectural and roadmap placement. Does this belong in code, a skill, the UI, or outside the product? Does it duplicate or clash with an existing feature, another planned version, or core product rules (mouse-first UI, local-first privacy, single-concern rollback)? Should it be split, merged, or moved?

**Cold-Reader Builder Clarity ("What is this about?").** Read **only** the spec — no chat history or side notes. Quote any line where implicit context is missing or where two capable builders could deliver incompatible implementations (missing CLI flags, schemas, defaults, exit codes, or `excluded` boundaries).

**Codebase Reality & Rollback.** Verify every cited file, line, symbol, test, and environment variable against the repository. Check whether the suggested `solution` works with current control flow, whether `touches` or `after` missed anything, and whether reverting the version leaves earlier versions working.

**Provability & Failure-Mode Breaker.** Check that every `MUST`/`MUST NOT` has a falsifiable `GIVEN`/`WHEN`/`THEN` scenario. Look for tests that skip quietly or check nothing, and name a concrete broken implementation or unhandled failure path (empty, duplicate, partial failure, wrong order, cross-OS) that would still pass the written `proof`.

## When the spec touches it

**Security, Privacy & Live-State Blast Radius** *(sandboxes, permissions, secrets, external calls, git/`$HOME`, auth, personal data).* Look for spoofing, prompt injection, path or symlink escape, unredacted secrets or personal data, and commands that can corrupt live user state or repositories.

**UX & Human Experience** *(UI panels, buttons, copy, CLI ergonomics).* Check mouse-first discoverability, empty/loading/error states, plain language without jargon, and visual clutter.

**Data, Migration & Compatibility** *(stored JSON/DB formats, caches, old history).* Check compatibility with existing saved files, partial writes, and clean rollback after new fields are written.

**Cost, Latency & Context Bloat** *(skills/prompts, subagent loops, CI tests).* Check always-loaded token overhead, loop amplification, and slow test paths.
