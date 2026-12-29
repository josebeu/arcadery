# Standards, RFCs & Research Sources

Arcadery's workflow gates, visual design, and legal hygiene are grounded in open engineering standards and empirical research — enforced natively in the Go helper (**v1.0.0+**) and across automated GitHub Actions CI, security, compliance, and provenance workflows (**v1.2.0+**, zero external SaaS accounts).

## Standards & RFCs Enforced in Core (v1.0.0+)

| Standard / Specification | Where Arcadery Enforces or Applies It |
| --- | --- |
| **RFC 2119 & RFC 8174** (Requirement Levels) | `arcadery roadmap ready` (`mine/roadmap.go`) refuses any spec whose `description` lacks uppercase `MUST`, `MUST NOT`, `SHOULD`, `SHOULD NOT`, or `MAY` requirement clauses, or lacks structured multi-line Markdown above 300 characters. |
| **Given-When-Then (BDD / Gherkin) & Definition of Done** | `arcadery roadmap ready` enforces uppercase `GIVEN`, `WHEN`, and `THEN` acceptance scenarios in every spec's `proof`, plus an explicit `Definition of Done` (or `dod` list). |
| **SemVer 2.0.0** (+ Opt-in Jira Hierarchy) | Default roadmaps enforce Semantic Versioning order (`patch` fix, `minor` feature, `major` breaking) and require matching `vX.Y.Z` tags before closing (`closable` in `mine/way.go`). Opt-in Jira mode supports Epics, Stories (`KEY-123`), `story/<KEY>` branches, and PR-based closing. |
| **RFC 3339 (UTC Timestamps)** | Stage history, planning marks, Ask timestamps, and run files serialize and validate timestamps strictly in UTC RFC 3339 (`mine/roadmap.go`, `mine/ask.go`). |
| **Keep a Changelog** (Human Release Notes) | SemVer releases require a matching human-readable heading in `CHANGELOG.md` before `arcadery roadmap stage <v> retro` closes the version (`mine/way.go`). |
| **WCAG 2.1 Contrast & Surface Tokens** | UI surfaces follow verified dark and light contrast rules (`themes/umbra.json`, `themes/cloud9.json`, `themes/dawn.json`): no italics, no tracked capitals, no shadows or glow, calm emerald `#20b67e` accent, and verified contrast ratios (`7:1` text/muted, ~`5:1` accents, `3:1` control borders, and `4.5:1` terminal `minimum_contrast` on light themes verified by `TestLightThemesRead`). |
| **SPDX (`Elastic-2.0`, `Apache-2.0`, `OFL-1.1`) & Apache-2.0 §4(b)** | Machine-readable license texts (`LICENSES/Elastic-2.0.txt`, `LICENSES/Apache-2.0.txt`, `LICENSES/OFL-1.1.txt`), `REUSE.toml`, `THIRD-PARTY-NOTICES.txt`, `CLA.md`, `TRADEMARKS.md`, and prominent modification notices on Herdr-adapted sidebar files (`mods/arcadery-sidebar/`) verified automatically by `TestCleanExportAndCheck` (`mine/clean_test.go`) and `.github/workflows/license.yml`. |
| **Agent Skills Open Format (`SKILL.md`)** | Portable Markdown skills with YAML frontmatter (`name`, `description`, `argument-hint`, `disable-model-invocation`) synced cleanly across Claude Code, Antigravity, Codex, Grok Build, and OpenCode without modifying original user/company skills. |

## Active CI, Security, Compliance & Provenance Gates (v1.2.0+)

Every automated gate runs strictly inside GitHub Actions using zero external accounts or third-party SaaS bots:

| Gate / Standard | Workflow & Enforcement |
| --- | --- |
| **Cross-Platform Go Matrix & JS/JSON Mod Checks** | `.github/workflows/ci.yml` (`ARC-206`): `go vet`, `go test ./...`, and native build on `ubuntu-latest`, `macos-latest`, `windows-latest`, plus Node.js ES module & JSON validation for `mods/arcadery*`, `layouts/arcadery.json`, `themes/*.json`, `settings.json`, `keys.json`. |
| **Secret Scanning & Privacy Boundary** | `.github/workflows/privacy.yml` (`ARC-207`): `arcadery check-clean .` + pinned SHA-256-verified Gitleaks CLI with narrow `.gitleaks.toml` allowlist. |
| **CodeQL, `govulncheck` & Dependabot** | `.github/workflows/codeql.yml` + `.github/dependabot.yml` (`ARC-208`): CodeQL over `go` and `javascript-typescript`, pinned `govulncheck` SARIF upload, weekly Dependabot with 7-day `github-actions` cooldown. |
| **REUSE 3.3 / SPDX & Dependency Policy** | `.github/workflows/license.yml` (`ARC-209`): SHA-pinned `fsfe/reuse-action`, `REUSE.toml`, `LICENSES/OFL-1.1.txt`, Go stdlib-only check, and bundled font coverage verification. |
| **OpenSSF Scorecard (GitHub-local SARIF)** | `.github/workflows/scorecard.yml` + `SECURITY.md` (`ARC-210`): `publish_results: false`, uploading SARIF strictly to GitHub Security. |
| **Workflow Security & SHA-Pinning Lint** | `.github/workflows/workflow-lint.yml` (`ARC-213`): pinned `actionlint`, `zizmor --offline`, 40-hex commit SHA audit across all workflows, and Dependabot cooldown check. |
| **DCO (`Signed-off-by`), Verbatim CLA & Legal Notices** | `.github/workflows/governance.yml` + `THIRD-PARTY-NOTICES.txt` (`ARC-214`): verifies all required legal/governance files, Apache-2.0 §4(b) headers, OFL-1.1 font notices, PR DCO trailers, and verbatim `CLA.md` acceptance via `gh api`. |
| **Documentation Structure, Links & Media Gate** | `.github/workflows/docs.yml` + `arcadery docs-check` (`ARC-217`, `ARC-212`): validates canonical `docs/` files, kebab-case naming, relative links/anchors (headings + HTML `id`), native-only badge allowlist, PNG `<= 1 MB`, WebP header + `<= 2 MB`. |
| **Reproducible Builds, CycloneDX 1.5 SBOM, OpenVEX & Attestations** | `.github/workflows/release.yml` + `security/openvex.json` (`ARC-211`, `ARC-215`): bit-for-bit reproducible builds (`CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false`, `-buildid=`), `arcadery export-clean` 5-target archives, `SHA256SUMS.txt`, CycloneDX 1.5 SBOM, OpenVEX v0.2.0, and native GitHub Artifact Attestations (`actions/attest-build-provenance`, `actions/attest-sbom`). |

### Required Status Checks for `Protect main` Ruleset

Once the `1.2.0` workflows have completed their first run on `main`, enable these exact check names under **Settings → Rules → Rulesets → `Protect main` → Require status checks to pass**:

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
- `Governance, Notices, DCO & CLA`
- `Docs Structure, Links & Media`

## Research, Engineering Decisions & Inspiration Sources

Arcadery's SDLC skills, isolation boundaries, and review architecture synthesize documented engineering research and our own empirical measurements:

- **Anthropic Engineering — Harness Design for Long-Running Apps** (`anthropic.com/engineering/harness-design-long-running-apps`) — Informed Arcadery's deterministic stage gating, isolated sessions, and handover discipline (`HANDOFF.md` / `MEMORY.md`).
- **Unhobbling Agent Harnesses** (`claude.dev/blog/unhobbling-agent-harnesses`) — Shaped per-step context isolation so each worker loads only the skills, MCP servers, and rules its step actually needs.
- **Multi-agent & agentic engineering papers** — arXiv `2604.21282`, `2602.17875`, and `2604.19049` (cited in Arcadery's SDLC design decisions).
- **EveryInc `compound-engineering-plugin` (`ce-code-review`) & `mattpocock/skills`** (`triage`, `code-review`, `retro`) — Inspired multi-angle adversarial code review with an independent disprover and structured post-release retros that turn lessons into deterministic checks first.
- **`genkovich/sdd` & O'Reilly / Eisele on spec sizing** — Guided concise half-page provable specs and our no-backlog rule (ideas go directly onto versioned roadmaps as drafts rather than piling up in a backward-looking backlog).
- **Arcadery's Empirical Adversarial-Review Benchmark (`ARC-039`)** — Benchmarked 5-angle adversarial review + disprover against a single ordinary reviewer on a disposable fixture with 5 planted bugs and 3 decoys (same model). Both caught 5/5 bugs with 0 false alarms on small single-file diffs, while full fan-out used ~10.6x uncached input tokens (211.7k vs 20.0k) and proved value on multi-file releases — directly driving our **risk-scaled review policy** (1 fresh reviewer on small low-risk diffs, full multi-angle + disprover on normal/high risk).
- **Herdr (`https://herdr.dev`, `https://github.com/herdrdev/herdr`, `https://github.com/herdrdev/herdr-app`)** — The native Rust/GPUI desktop agent host that Arcadery extends.
