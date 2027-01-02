# Standards, RFCs & Research Sources

Arcadery's workflow gates, visual design and legal hygiene rest on open standards and research, enforced in the Go helper and in GitHub Actions.

<a id="badges"></a>

## What the README badges prove

Each badge is the latest result on `main` of the check below; the release badge only shows the latest published version.

| Standard | What we check | Job that proves it | What it does not cover |
| --- | --- | --- | --- |
| Semantic Versioning 2.0.0 | Released `CHANGELOG.md` headings and `v*` tags are SemVer versions; headings go from highest to lowest. One exception: an extra release `X.Y.Z-N` comes after `X.Y.Z`. | `Semantic Versioning` | Whether a change got the right major, minor or patch number. |
| Keep a Changelog 1.1.0 | The structure of `CHANGELOG.md`: `[Unreleased]`, dated version headings, the six change groups, version links. | `Keep a Changelog` | Whether the entries are complete or well written. |
| RFC 2119 and 8174 | `arcadery roadmap ready` refuses a spec without uppercase requirement words (the same test covers its Given-When-Then and Definition of Done checks). | `RFC 2119 and 8174` | Whether Arcadery's own documents use the words correctly. |
| Agent Skills | Frontmatter of the shipped `SKILL.md` files against the specification's fields. | `Agent Skills` | Not a run of the reference validator `skills-ref`, which refuses the two extra Claude Code fields allowed here (`argument-hint`, `disable-model-invocation`). |
| REUSE 3.3 / SPDX | License and copyright information of the repository's files; no third-party Go modules; bundled fonts marked OFL-1.1. | `REUSE & Dependency Allowlist` | Whether the chosen licenses are legally right. |
| Developer Certificate of Origin 1.1 | Each commit of a pull request, or of a push to `main`, has a `Signed-off-by` line. | `Developer Certificate of Origin` | Earlier commits, some of which have no sign-off; who actually signed. |
| Contributor Covenant 2.1 | `CODE_OF_CONDUCT.md` names version 2.1, has its main sections and an address to report to. | `Contributor Covenant` | An exact match with the original text, or that reports are answered. |
| WCAG 2.1 contrast | In the Dark, Dawn and Cloud 9 themes: text and state colors at 4.5:1 (1.4.3) and the idle mark at 3:1 (1.4.11) on rails, sessions and panels; light themes are held to stricter ratios. | `WCAG contrast` | Borders and controls, the dark theme's ANSI black, harness themes, and every other WCAG criterion. This is not WCAG conformance. |
| Reproducible build | The Go binary, built twice from the same tree on one Linux runner, is identical. | `Reproducible build` | Builds on different machines, release archives and the SBOM (it carries a timestamp). |
| CodeQL and govulncheck | CodeQL over Go and JavaScript; known reachable Go vulnerabilities. | `CodeQL (go)`, `CodeQL (javascript-typescript)`, `govulncheck` | Problems the analyzers don't find. |
| Secrets and private paths | `arcadery check-clean` and a Gitleaks scan. | `check-clean & Gitleaks` | Secrets that match no rule or are allowlisted in `.gitleaks.toml`. |
| Pinned actions | Workflow actions pinned by commit SHA, `actionlint`, `zizmor --offline`, Dependabot cooldown. | `actionlint, zizmor & SHA-Pinning Audit` | Container images an action pulls by tag. |
| Linux, macOS, Windows | `go vet`, `go test` and a build on each system. | `Go (ubuntu-latest)`, `Go (macos-latest)`, `Go (windows-latest)` | The app's screens inside Herdr. |

## Also enforced in the Go helper

| Practice | Where |
| --- | --- |
| **Given-When-Then and Definition of Done** | `arcadery roadmap ready` wants uppercase `GIVEN`, `WHEN` and `THEN` in every spec's `proof`, and a `Definition of Done` (or `dod` list). It does not parse Gherkin syntax. |
| **SemVer and opt-in Jira** | A version closes with a matching `vX.Y.Z` tag (`closable` in `mine/way.go`). Jira mode uses Epics, Stories (`KEY-123`), `story/<KEY>` branches and pull requests. |
| **Changelog heading** | A version closes only when a project that keeps a `CHANGELOG.md` has a heading for it (`mine/way.go`). |
| **RFC 3339** | Roadmap stage times, planning marks, Ask records and run files are written in UTC. |

## Other CI and release checks

| Check | Workflow and limits |
| --- | --- |
| **Mods and JSON** | `ci.yml`: JavaScript modules and JSON files of the mods, layout, themes and settings parse. |
| **Legal notices and CLA** | `governance.yml`: required legal files, Apache-2.0 §4(b) headers on the adapted sidebar files, third-party notices, and on pull requests the author's `CLA.md` confirmation, from everyone but the repository owner and `dependabot[bot]`. |
| **Documentation** | `docs.yml` (`arcadery docs-check`): canonical files, names, relative links and anchors, image sources and sizes. |
| **OpenSSF Scorecard** | `scorecard.yml`: results go to the repository's code scanning; no score is published. |
| **Releases** | `release.yml`: Go binaries built with `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false` and `-buildid=`, five archives, `SHA256SUMS.txt`, a CycloneDX 1.5 SBOM and GitHub artifact attestations. |
| **OpenVEX** | `security/openvex.json` is attached to releases. It is a placeholder: it assesses no vulnerability. |

### Required Status Checks for `Protect main` Ruleset

Once the workflows have completed their first run on `main`, enable these exact check names under **Settings → Rules → Rulesets → `Protect main` → Require status checks to pass**:

- `Go (ubuntu-latest)`
- `Go (macos-latest)`
- `Go (windows-latest)`
- `JS Mods & JSON Validation`
- `check-clean & Gitleaks`
- `CodeQL (go)`
- `CodeQL (javascript-typescript)`
- `govulncheck`
- `REUSE & Dependency Allowlist`
- `actionlint, zizmor & SHA-Pinning Audit`
- `Governance, Notices & CLA`
- `Docs Structure, Links & Media`
- `Semantic Versioning`
- `Keep a Changelog`
- `WCAG contrast`
- `Reproducible build`
- `Agent Skills`
- `Contributor Covenant`
- `RFC 2119 and 8174`
- `Developer Certificate of Origin`

## Research, Engineering Decisions & Inspiration Sources

Arcadery's SDLC skills, isolation boundaries, and review architecture synthesize documented engineering research and our own empirical measurements:

- **StrongDM Software Factory (`factory.strongdm.ai`) & Dan Shapiro's Five Levels** — L4 spec-driven execution and L5 dark-factory software delivery, shifting trust from manual diff-skimming and vibe coding to provable specs, automated verification, and deterministic guardrails.
- **Harness² (`arXiv:2610.14224`, `google-research/harness2`)** — Recursive agent harnessing across tasks by evolving skills, guardrails, tools, and orchestration loops rather than relying on static prompts.
- **Anthropic Engineering — Harness Design for Long-Running Apps** (`anthropic.com/engineering/harness-design-long-running-apps`) — Informed Arcadery's deterministic stage gating, isolated sessions, and handover discipline (`HANDOFF.md` / `MEMORY.md`).
- **Unhobbling Agent Harnesses** (`claude.dev/blog/unhobbling-agent-harnesses`) — Shaped per-step context isolation so each worker loads only the skills, MCP servers, and rules its step actually needs.
- **Adversarial review & multi-agent verification papers** — `arXiv:2608.18167` (grounded structured disagreement to prevent critic capitulation), `arXiv:2604.19049` (*Refute-or-Promote* disprover gating), `arXiv:2602.17875` (*MultiVer*; v2 showed naive union voting produces high false-positive rates on paired fixed code, motivating an independent disprover), and `arXiv:2604.21282` (heterogeneous expert + low-cost verifier on synthetic NIST Juliet single-function C/C++ cases).
- **EveryInc `compound-engineering-plugin` (`ce-code-review`) & `mattpocock/skills`** (`triage`, `code-review`, `retro`) — Inspired multi-angle adversarial code review with an independent disprover and structured post-release retros that turn lessons into deterministic checks first.
- **`genkovich/sdd` & O'Reilly / Eisele on spec sizing** — Guided concise half-page provable specs and our no-backlog rule (ideas go directly onto versioned roadmaps as drafts rather than piling up in a backward-looking backlog).
- **Arcadery's Empirical Review Pilot (`ARC-039`)** — Small-diff pilot on a disposable fixture with 5 planted bugs and 3 benign decoys (same model). One ordinary reviewer matched 5-angle + disprover (5/5 bugs, 0 false alarms) at ~10.6x fewer uncached input tokens (20.0k vs 211.7k) — directly driving our **risk-scaled review policy** to skip multi-angle fan-out on small, low-risk diffs and reserve it for normal and high-risk releases.
- **Herdr (`https://herdr.dev`, `https://github.com/herdrdev/herdr`, `https://github.com/herdrdev/herdr-app`)** — The native Rust/GPUI desktop agent host that Arcadery extends.
