# Standards, RFCs & Research Sources

Arcadery's workflow gates, visual design, and legal hygiene are grounded in open engineering standards and empirical research — with an explicit boundary between what is **enforced today (v1.0.0)** and what is **planned for v1.2.0 CI & compliance automation**.

## Standards & RFCs Matched Today (v1.0.0)

| Standard / Specification | Where Arcadery Enforces or Applies It |
| --- | --- |
| **RFC 2119 & RFC 8174** (Requirement Levels) | `arcadery roadmap ready` (`mine/roadmap.go`) refuses any spec whose `description` lacks uppercase `MUST`, `MUST NOT`, `SHOULD`, `SHOULD NOT`, or `MAY` requirement clauses, or lacks structured multi-line Markdown above 300 characters. |
| **Given-When-Then (BDD / Gherkin) & Definition of Done** | `arcadery roadmap ready` enforces uppercase `GIVEN`, `WHEN`, and `THEN` acceptance scenarios in every spec's `proof`, plus an explicit `Definition of Done` (or `dod` list). |
| **SemVer 2.0.0** (+ Opt-in Jira Hierarchy) | Default roadmaps enforce Semantic Versioning order (`patch` fix, `minor` feature, `major` breaking) and require matching `vX.Y.Z` tags before closing (`closable` in `mine/way.go`). Opt-in Jira mode supports Epics, Stories (`KEY-123`), `story/<KEY>` branches, and PR-based closing. |
| **RFC 3339 (UTC Timestamps)** | Stage history, planning marks, Ask timestamps, and run files serialize and validate timestamps strictly in UTC RFC 3339 (`mine/roadmap.go`, `mine/ask.go`). |
| **Keep a Changelog** (Human Release Notes) | SemVer releases require a matching human-readable heading in `CHANGELOG.md` before `arcadery roadmap stage <v> retro` closes the version (`mine/way.go`). |
| **Umbra Design System (v2.1.1) & WCAG Contrast Targets** | UI surfaces follow `umbra-sh/design-system` tokens (`themes/umbra.json`, `themes/cloud9.json`, `themes/dawn.json`): no italics, no tracked capitals, no shadows or glow, calm emerald `#20b67e` accent, and verified contrast ratios (`7:1` text/muted, ~`5:1` accents, `3:1` control borders, and `4.5:1` terminal `minimum_contrast` on light themes verified by `TestLightThemesRead`). |
| **SPDX (`Elastic-2.0`, `Apache-2.0`) & Apache-2.0 §4(b)** | Machine-readable license texts (`LICENSES/Elastic-2.0.txt`, `LICENSES/Apache-2.0.txt`), `THIRD-PARTY-NOTICES.txt`, `CLA.md`, `TRADEMARKS.md`, and prominent modification notices on Herdr-adapted sidebar files (`mods/arcadery-sidebar/`) verified automatically by `TestCleanExportAndCheck` (`mine/clean_test.go`). |
| **Agent Skills Open Format (`SKILL.md`)** | Portable Markdown skills with YAML frontmatter (`name`, `description`, `argument-hint`, `disable-model-invocation`) synced cleanly across Claude Code, Antigravity, Codex, Grok Build, and OpenCode without modifying original user/company skills. |

## Standards Planned for v1.2.0 (Not Active Yet)

Version **1.2.0** (*CI, Security, Compliance & Release Automation*) is planned to add automated GitHub Actions gates using zero external SaaS accounts:

- **REUSE / SPDX CLI** automated license & copyright header linting (`ARC-209`).
- **DCO (`Signed-off-by`)** commit trailer + repo-local `CLA.md` PR verification (`ARC-214`).
- **OpenSSF Scorecard** (GitHub-local SARIF, `publish_results: false`), `SECURITY.md`, and SHA-pinned Actions with `zizmor` + `actionlint` (`ARC-210`, `ARC-213`).
- **CodeQL** (Go + JS), **`govulncheck`**, **Gitleaks**, and **Dependabot** (`ARC-207`, `ARC-208`).
- **Reproducible Go builds** (`-trimpath`, `-buildid=`, `CGO_ENABLED=0`), **CycloneDX SBOMs**, **OpenVEX** statements (EU Cyber Resilience Act readiness), and native **GitHub Artifact Attestations** (`ARC-211`, `ARC-215`).
- **Docs structure & link validation CI gate** validating the canonical `1.1.0` `docs/` tree (`ARC-217`).

## Research, Engineering Decisions & Inspiration Sources

Arcadery's SDLC skills, isolation boundaries, and review architecture synthesize documented engineering research and our own empirical measurements:

- **Anthropic Engineering — Harness Design for Long-Running Apps** (`anthropic.com/engineering/harness-design-long-running-apps`) — Informed Arcadery's deterministic stage gating, isolated sessions, and handover discipline (`HANDOFF.md` / `MEMORY.md`).
- **Unhobbling Agent Harnesses** (`claude.dev/blog/unhobbling-agent-harnesses`) — Shaped per-step context isolation so each worker loads only the skills, MCP servers, and rules its step actually needs.
- **Multi-agent & agentic engineering papers** — arXiv `2604.21282`, `2602.17875`, and `2604.19049` (cited in Arcadery's SDLC design decisions).
- **EveryInc `compound-engineering-plugin` (`ce-code-review`) & `mattpocock/skills`** (`triage`, `code-review`, `retro`) — Inspired multi-angle adversarial code review with an independent disprover and structured post-release retros that turn lessons into deterministic checks first.
- **`genkovich/sdd` & O'Reilly / Eisele on spec sizing** — Guided concise half-page provable specs and our no-backlog rule (ideas go directly onto versioned roadmaps as drafts rather than piling up in a backward-looking backlog).
- **Arcadery's Empirical Adversarial-Review Benchmark (`ARC-039`)** — Benchmarked 5-angle adversarial review + disprover against a single ordinary reviewer on a disposable fixture with 5 planted bugs and 3 decoys (same model). Both caught 5/5 bugs with 0 false alarms on small single-file diffs, while full fan-out used ~10.6x uncached input tokens (211.7k vs 20.0k) and proved value on multi-file releases — directly driving our **risk-scaled review policy** (1 fresh reviewer on small low-risk diffs, full multi-angle + disprover on normal/high risk).
- **Herdr (`https://herdr.dev`, `https://github.com/herdrdev/herdr`, `https://github.com/herdrdev/herdr-app`)** — The native Rust/GPUI desktop agent host that Arcadery extends.
- **Umbra Design System (`umbra-sh/design-system`)** — Visual token language, LifecycleRail, SmokeField aesthetic, and strict contrast/restraint discipline.
