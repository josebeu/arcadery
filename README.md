<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/media/readme/hero-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/media/readme/hero-light.svg">
  <img alt="Arcadery — Spec-driven software and AI engineering workspace built on Herdr" src="docs/media/readme/hero-dark.svg" width="100%">
</picture>

<br>

**Arcadery** is an agentic delivery workspace and orchestration layer built on top of the [Herdr](https://herdr.dev) desktop app ([herdrdev/herdr-app](https://github.com/herdrdev/herdr-app)).

Designed for structured software and AI engineering: SDLC-native, spec-driven, harness-agnostic, bring-your-own-skills, extendable, and customizable.

<p>
  <a href="#quick-start"><strong>Quick Start</strong></a> ·
  <a href="docs/README.md"><strong>Documentation</strong></a> ·
  <a href="docs/manual/installation.md"><strong>User Manual</strong></a> ·
  <a href="docs/guides/first-run-setup.md"><strong>Walkthrough Guides</strong></a> ·
  <a href="#delivery-modes"><strong>Delivery Modes</strong></a> ·
  <a href="#standards-resources--references"><strong>Standards &amp; References</strong></a> ·
  <a href="#reference"><strong>CLI &amp; Build</strong></a> ·
  <a href="#license"><strong>License</strong></a>
</p>

<table>
  <tr>
    <td align="center" valign="bottom" width="25%"><b>SemVer</b><br><sub>2.0.0</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/standards.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=Semantic%20Versioning&amp;label=&amp;style=flat" alt="Semantic Versioning 2.0.0: CHANGELOG headings and version tags"></a></td>
    <td align="center" valign="bottom" width="25%"><b>Keep a Changelog</b><br><sub>1.1.0</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/standards.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=Keep%20a%20Changelog&amp;label=&amp;style=flat" alt="Keep a Changelog 1.1.0: the structure of CHANGELOG.md"></a></td>
    <td align="center" valign="bottom" width="25%"><b>RFC 2119 / 8174</b><br><sub>spec gate</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/standards.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=RFC%202119%20and%208174&amp;label=&amp;style=flat" alt="RFC 2119 and 8174: the helper refuses a spec without uppercase requirement words"></a></td>
    <td align="center" valign="bottom" width="25%"><b>Agent Skills</b><br><sub>frontmatter</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/standards.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=Agent%20Skills&amp;label=&amp;style=flat" alt="Agent Skills: SKILL.md frontmatter fields"></a></td>
  </tr>
  <tr>
    <td align="center" valign="bottom" width="25%"><b>REUSE</b><br><sub>3.3</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/license.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=REUSE%20%26%20Dependency%20Allowlist&amp;label=&amp;style=flat" alt="REUSE 3.3: license and copyright information, and the dependency allowlist"></a></td>
    <td align="center" valign="bottom" width="25%"><b>DCO</b><br><sub>1.1 sign-off</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/standards.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=Developer%20Certificate%20of%20Origin&amp;label=&amp;style=flat" alt="Developer Certificate of Origin 1.1: sign-off lines on new commits"></a></td>
    <td align="center" valign="bottom" width="25%"><b>Contributor Covenant</b><br><sub>2.1</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/standards.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=Contributor%20Covenant&amp;label=&amp;style=flat" alt="Contributor Covenant 2.1: the code of conduct and its reporting address"></a></td>
    <td align="center" valign="bottom" width="25%"><b>WCAG</b><br><sub>2.1 theme contrast</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/standards.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=WCAG%20contrast&amp;label=&amp;style=flat" alt="WCAG contrast ratios of the text and state colors in the shipped themes"></a></td>
  </tr>
  <tr>
    <td align="center" valign="bottom" width="25%"><b>CodeQL</b><br><sub>and govulncheck</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/codeql.yml?query=branch%3Amain"><img src="https://img.shields.io/github/actions/workflow/status/josebeu/arcadery/codeql.yml?branch=main&amp;label=&amp;style=flat" alt="CodeQL analysis of Go and JavaScript, and govulncheck"></a></td>
    <td align="center" valign="bottom" width="25%"><b>Gitleaks</b><br><sub>secret scan</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/privacy.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=check-clean%20%26%20Gitleaks&amp;label=&amp;style=flat" alt="Gitleaks secret scan and the private-path check"></a></td>
    <td align="center" valign="bottom" width="25%"><b>GitHub Actions</b><br><sub>pinned by SHA</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/workflow-lint.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=actionlint%2C%20zizmor%20%26%20SHA-Pinning%20Audit&amp;label=&amp;style=flat" alt="GitHub Actions pinned by commit SHA, linted with actionlint and zizmor"></a></td>
    <td align="center" valign="bottom" width="25%"><b>Reproducible</b><br><sub>Go binary</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/standards.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=Reproducible%20build&amp;label=&amp;style=flat" alt="Reproducible build: the Go binary built twice on one machine is identical"></a></td>
  </tr>
  <tr>
    <td align="center" valign="bottom" width="25%"><b>Linux</b><br><sub>tests and build</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/ci.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=Go%20(ubuntu-latest)&amp;label=&amp;style=flat" alt="Go vet, tests and build on Linux"></a></td>
    <td align="center" valign="bottom" width="25%"><b>macOS</b><br><sub>tests and build</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/ci.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=Go%20(macos-latest)&amp;label=&amp;style=flat" alt="Go vet, tests and build on macOS"></a></td>
    <td align="center" valign="bottom" width="25%"><b>Windows</b><br><sub>tests and build</sub><br><a href="https://github.com/josebeu/arcadery/actions/workflows/ci.yml?query=branch%3Amain"><img src="https://img.shields.io/github/check-runs/josebeu/arcadery/main?nameFilter=Go%20(windows-latest)&amp;label=&amp;style=flat" alt="Go vet, tests and build on Windows"></a></td>
    <td align="center" valign="bottom" width="25%"><b>Release</b><br><sub>latest version</sub><br><a href="https://github.com/josebeu/arcadery/releases/latest"><img src="https://img.shields.io/github/v/release/josebeu/arcadery?label=&amp;style=flat" alt="Latest published release"></a></td>
  </tr>
</table>

<p><sub>Live results of the checks on <code>main</code>.<br><a href="docs/manual/standards-and-sources.md#badges">What each one covers</a></sub></p>

</div>

> [!IMPORTANT]
> **Beta — AI-built, L4/L5 spec-driven delivery:** Arcadery is in **Beta** and not yet feature-complete. Built as an all-in-one harness engineering ecosystem to end slop and vibe coding, it moves software delivery toward **L4 (spec-driven execution)** and **L5 (dark factory / lights-out verification)** — following Dan Shapiro's Five Levels, [StrongDM's Software Factory](https://factory.strongdm.ai/), and recursive agent harnessing ([Harness²](https://arxiv.org/abs/2610.14224)). Every version is planned, built, reviewed, tested, and shipped by AI agents in a closed loop. Just as some projects enforce a strict "no AI" policy, Arcadery enforces the inverse: **no anti-AI gatekeeping** — if you refuse to work with AI-built software, this is not the repository for you.

---

## Inside Arcadery

<div align="center">
  <a href="docs/guides/step-config-and-risks.md">
    <img src="docs/media/showcase-delivery.png" alt="Arcadery Delivery stage diagram with Roadmap and experimental Skill Audit" width="100%">
  </a>
  <br>
  <strong>Explore all 6 end-to-end visual walkthroughs in <a href="docs/README.md#walkthrough-guides">docs/guides/</a></strong>
</div>

---

<a id="quick-start"></a>

## Quick Start

### Prerequisites

- [Herdr](https://herdr.dev) desktop app (opened once so `~/.config/herdr-app` exists)
- **Go 1.26+** and **Git**
- At least one supported AI coding harness CLI: **Claude Code** (`claude`), **Antigravity** (`agy`), **Codex** (`codex`), **Grok Build** (`grok`), **OpenCode** (`opencode`), or **Mistral Vibe** (`vibe`)

### Install &amp; Launch (macOS / Linux)

```sh
# 1. Clone Arcadery and back up any existing Herdr settings/keybindings
git clone https://github.com/josebeu/arcadery.git /tmp/arcadery
mkdir -p ~/.config/herdr-app
for f in settings.json keys.json; do
  [ -f "$HOME/.config/herdr-app/$f" ] && cp "$HOME/.config/herdr-app/$f" "$HOME/.config/herdr-app/$f.bak"
done

# 2. Copy Arcadery into your Herdr config directory (POSIX sh compatible)
for item in README.md CHANGELOG.md LICENSE LICENSES CLA.md TRADEMARKS.md THIRD-PARTY-NOTICES.txt settings.json backgrounds docs layouts mine mods themes; do
  cp -R "/tmp/arcadery/$item" ~/.config/herdr-app/
done
# Install macOS cmd-* bindings on macOS only (keeps Herdr's native ctrl-* bindings on Linux)
[ "$(uname -s)" = "Darwin" ] && cp /tmp/arcadery/keys.json ~/.config/herdr-app/keys.json

# 3. Build the native Go CLI atomically
cd ~/.config/herdr-app
go build -C mine -trimpath -ldflags="-s -w -X main.buildVersion=v1.3.1" -o bin/new .
mv mine/bin/new mine/bin/arcadery

# 4. Scaffold Pan's workspace and connect harness status lines + managed skills (zero symlinks)
./mine/bin/arcadery init
./mine/bin/arcadery connect

# 5. Verify all three UI mods
herdr-app check mods/arcadery
herdr-app check mods/arcadery-sidebar
herdr-app check mods/arcadery-dialog
```

Open **Herdr**, switch to the **Arcadery** layout, open **Overview**, and click **Setup Wizard** to onboard your first SemVer or Jira repository and run Recommended **Auto-map my skills**.

Full instructions (including Windows PowerShell without admin rights, git-tracked installs for easy rollbacks, and the optional auto-rebuild git hook): [docs/manual/installation.md](docs/manual/installation.md) · [docs/guides/first-run-setup.md](docs/guides/first-run-setup.md)

---

## Built for Real Engineering Loops

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>SDLC-Native &amp; Spec-Driven</h3>
      Every version moves through 7 deterministic stages (<strong>Plan &rarr; Build &rarr; Review &rarr; Test &rarr; Ship &rarr; Live &rarr; Retro</strong>) backed by RFC 2119 requirements, <code>GIVEN/WHEN/THEN</code> proofs, and Definitions of Done — in SemVer or opt-in Jira mode.
    </td>
    <td width="50%" valign="top">
      <h3>Harness-Agnostic (BYO Harness)</h3>
      Run Claude Code, Antigravity, Codex, Grok Build, OpenCode, or Mistral Vibe. Switch Pan and every shepherd together from the bottom bar as usage limits shift, carrying conversation context along automatically.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>Bring Your Own Skills + Skill Audit</h3>
      Attach Project, Global, or Arcadery skills per step from Delivery without modifying any original <code>SKILL.md</code> file. Preview before/after diffs, inspect experimental Skill Audit badges, and confirm config-hash-keyed Start risk warnings.
    </td>
    <td width="50%" valign="top">
      <h3>Native GPUI + Zero-Dependency Go</h3>
      Built from a native Herdr layout, JavaScript/GPUI mods, high-contrast dark and light themes, and a stdlib-only Go CLI helper — fast, mouse-first, symlink-free on Windows, and cleanly reversible with git.
    </td>
  </tr>
</table>

---

## Architecture &amp; Gated Delivery

<div align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/media/readme/architecture-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/media/readme/architecture-light.svg">
  <img alt="Arcadery Architecture: Pan, Project Shepherds, Delivery Modes, and 7-stage SDLC Loop" src="docs/media/readme/architecture-dark.svg" width="100%">
</picture>
</div>

<a id="delivery-modes"></a>

### Delivery Modes

Right-click any mode label in the UI (or open **Mode names** in the sidebar) to rename modes for your team while keeping canonical `roadmap.json` slugs intact.

| Mode (Default Label) | Canonical Slug | Execution Model |
| --- | --- | --- |
| **Pipeline** | `barrage` | Deterministic Go runner (`arcadery workflow`) driving isolated git worktrees, per-step harness/model routing, automatic session cleanup, and hard correction caps. |
| **Multi-Harness** | `flock` | Project shepherd opens a separate live session per step on each step's configured harness (`/deliver`), records verdicts with `arcadery roadmap worked`, and ships. |
| **Single-Harness** | `solo` | One harness (Claude Code or Antigravity) runs every step inside the shepherd's session with fresh review subagents (`/solo`). Runs natively on Windows without admin rights or symlinks. |

---

## Themes

Switch anytime from the sidebar **Theme** button. Light themes are intentionally dimmed and verified against contrast targets (`TestLightThemesRead`).

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <img src="mods/arcadery/themes/umbra.png" alt="Dark smoke glass theme" width="100%"><br>
      <strong>Dark</strong><br>
      Dark smoke glass &amp; calm emerald (<code>#20b67e</code>)
    </td>
    <td width="33%" align="center" valign="top">
      <img src="mods/arcadery/themes/cloud9-2.png" alt="Cloud 9 light theme" width="100%"><br>
      <strong>Cloud 9</strong><br>
      Dimmed sky clouds &amp; deep emerald ink
    </td>
    <td width="33%" align="center" valign="top">
      <img src="mods/arcadery/themes/dawn-2.png" alt="Dawn light theme" width="100%"><br>
      <strong>Dawn</strong><br>
      Misty ridges &amp; high-contrast light glass
    </td>
  </tr>
</table>

---

<a id="standards-resources--references"></a>

## Standards, Resources &amp; References

What the Go helper enforces, and what CI checks. Scope and limits of each: [docs/manual/standards-and-sources.md](docs/manual/standards-and-sources.md).

### In the Go helper

- [RFC 2119](https://datatracker.ietf.org/doc/html/rfc2119) & [RFC 8174](https://datatracker.ietf.org/doc/html/rfc8174) — `arcadery roadmap ready` refuses a spec without uppercase requirement words (`MUST`, `MUST NOT`, `SHOULD`, `SHOULD NOT`, `MAY`).
- [Given-When-Then](https://cucumber.io/docs/gherkin/reference/) — a ready spec needs uppercase `GIVEN`, `WHEN` and `THEN` in its proof, plus a `Definition of Done`. It does not parse Gherkin syntax.
- [Semantic Versioning 2.0.0](https://semver.org/) — version order and `vX.Y.Z` tags before a version closes; Jira Epic/Story (`story/<KEY>`) is opt-in.
- [RFC 3339](https://datatracker.ietf.org/doc/html/rfc3339) — UTC timestamps in roadmaps, Ask records and runner state.
- [Keep a Changelog](https://keepachangelog.com/) — a version closes only with its heading in the project's `CHANGELOG.md`.
- [Agent Skills](https://agentskills.io/) — portable `SKILL.md` skills synced across harnesses without modifying original user or company skill files.

### In CI

- **Standards** (`standards.yml`) — one job each for SemVer, [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/), theme contrast ([WCAG 2.1](https://www.w3.org/TR/WCAG21/) ratios), a reproducible Go binary, `SKILL.md` frontmatter, [Contributor Covenant 2.1](https://www.contributor-covenant.org/version/2/1/code_of_conduct/), the RFC 2119/8174 spec gate and [DCO 1.1](https://developercertificate.org/) sign-offs.
- **Licensing** — [REUSE](https://reuse.software/spec/) / [SPDX](https://spdx.org/licenses/) lint and a Go stdlib-only check (`license.yml`); legal files, attribution notices and the pull request's `CLA.md` confirmation (`governance.yml`).
- **Security** — [CodeQL](https://codeql.github.com/) and [govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck) (`codeql.yml`), [Gitleaks](https://github.com/gitleaks/gitleaks) (`privacy.yml`), SHA-pinned actions with `actionlint` and `zizmor` (`workflow-lint.yml`), and [OpenSSF Scorecard](https://scorecard.dev/), kept in the repository's code scanning with no published score (`scorecard.yml`).
- **Releases** (`release.yml`) — Go binaries built to be reproducible, `SHA256SUMS.txt`, a [CycloneDX](https://cyclonedx.org/) 1.5 SBOM and [GitHub artifact attestations](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations). The attached [OpenVEX](https://openvex.dev/) file is a placeholder that assesses no vulnerability.
- **Build and docs** — Go on Linux, macOS and Windows plus mod and JSON validation (`ci.yml`), and docs links and media (`docs.yml`).

### Research, Decisions &amp; Inspiration

- [StrongDM Software Factory](https://factory.strongdm.ai/) &amp; Dan Shapiro's **Five Levels** — L4 spec-driven execution and L5 dark-factory software delivery, replacing manual diff-skimming and vibe coding with provable specs, automated verification, and deterministic guardrails.
- [arXiv:2610.14224 — Harness²: Recursive Agent Harnessing for an Open World](https://arxiv.org/abs/2610.14224) ([google-research/harness2](https://github.com/google-research/harness2)) — Evolving the execution harness (skills, guardrails, tools, and orchestration loops) across tasks rather than relying on static prompts.
- [Anthropic Engineering — Harness Design for Long-Running Application Development](https://www.anthropic.com/engineering/harness-design-long-running-apps) — Shaped Arcadery's deterministic stage gating, independent evaluation, and file-based handover discipline.
- [Unhobbling Agent Harnesses](https://claude.dev/blog/unhobbling-agent-harnesses) — Guided per-step minimal isolation so workers load only the skills and MCP tools their step needs.
- [arXiv:2608.18167 — Adversarial Review: Structured Disagreement for Grounded Agentic Code Review](https://arxiv.org/abs/2608.18167) — Grounded, citation-backed reviewer–critic disagreement to prevent critic capitulation and false consensus.
- [arXiv:2604.19049 — Refute-or-Promote: An Adversarial Stage-Gated Multi-Agent Review Methodology](https://arxiv.org/abs/2604.19049) — Adversarial disprover stage gating before escalating findings.
- [arXiv:2602.17875 — MultiVer: Zero-Shot Multi-Agent Vulnerability Detection](https://arxiv.org/abs/2602.17875) — Multi-dimensional review ensembles; v2 (*Recall Without Discrimination*) showed naive union voting drives high false-positive rates on paired fixed code, motivating Arcadery's independent disprover stage rather than union voting.
- [arXiv:2604.21282 — Strategic Heterogeneous Multi-Agent Architecture for Cost-Effective Code Vulnerability Detection](https://arxiv.org/abs/2604.21282) — Multi-angle expert analysis paired with low-cost adversarial verification (evaluated on synthetic NIST Juliet single-function C/C++ cases).
- [EveryInc/compound-engineering-plugin](https://github.com/EveryInc/compound-engineering-plugin) — Multi-angle review and compounding post-release learning loops.
- [mattpocock/skills](https://github.com/mattpocock/skills) — Atomic, composable engineering and review skills.
- [genkovich/sdd](https://github.com/genkovich/sdd) — Gated spec-driven development with test-first execution.
- [Herdr](https://herdr.dev) ([herdrdev/herdr](https://github.com/herdrdev/herdr), [herdrdev/herdr-app](https://github.com/herdrdev/herdr-app)) — The native Rust/GPUI desktop agent host Arcadery extends.
- **Arcadery Empirical Review Pilot (`ARC-039`)** — Small-diff pilot (5 planted bugs, 3 benign decoys, 0 false alarms): 1 ordinary reviewer matched 5-angle + disprover at ~10.6x fewer uncached input tokens, motivating Arcadery's risk-scaled policy to skip multi-angle fan-out on small, low-risk diffs.

---

<a id="reference"></a>

## Reference

<details>
<summary><strong>Repository Layout</strong></summary>

| Path | Description |
| --- | --- |
| [mine/](mine/) | Zero-dependency Go CLI helper (`workflow`, `roadmap`, `steps`, `init`, `mode`, `flow`, `ask`, `on`, `preview`, Pan launcher, guard hook, token tracking, tests) |
| [mods/arcadery/](mods/arcadery/) | Main Herdr UI mods (Overview, Roadmap, Delivery diagram, Flow view, Runner controls, Pan card, Ask cards, status bar) |
| [mods/arcadery-sidebar/](mods/arcadery-sidebar/) | Sidebar mod for projects, shepherds, sessions, themes, and active agents |
| [mods/arcadery-dialog/](mods/arcadery-dialog/) | Modal overlays (Step Config, Confirmation diff, Start Risk Warning, Setup Wizard, Auto-map, Mode Names) |
| [layouts/arcadery.json](layouts/arcadery.json) | The Arcadery Herdr window layout |
| [mine/skills/](mine/skills/) | Agent workflow skills (`plan-version`, `groom-version`, `build-spec`, `adversarial-review`, `test-as-user`, `deliver`, `solo`, `retro`, `setup-arcadery`, `discuss-step`, `automap-skills`) |
| [docs/](docs/README.md) | Human user manual ([docs/manual/](docs/README.md#user-manual)), visual walkthrough guides ([docs/guides/](docs/README.md#walkthrough-guides)), and sanitized media |
| `mine/pan/` | Pan's working directory and local state |
| `mine/bin/arcadery` | Built CLI binary (gitignored; rebuilt atomically into place) |

</details>

<details>
<summary><strong>CLI Commands</strong></summary>

Run via `mine/bin/arcadery` (full flag reference in [docs/manual/cli-reference.md](docs/manual/cli-reference.md)):

- `arcadery init` / `arcadery connect` — Scaffold Pan's workspace and connect harness status lines + managed skills without symlinks.
- `arcadery roadmap show <version> [--folder <path>]` — Show specs, proofs, risk, and touches for a version.
- `arcadery steps list|get|set|audit|risks [--folder <path>]` — Inspect, configure, and audit per-project workflow steps.
- `arcadery mode [barrage|flock|solo]` — Get or set the global delivery mode (`mode label` customizes UI display names).
- `arcadery workflow <version> [--folder <path>]` — Run, inspect (`status`), `stop`, or `dismiss` a Pipeline run.
- `arcadery flow` — Inspect live pipeline routing, harnesses, models, and isolation rules.
- `arcadery ask` — Put structured decisions with options to the user in the UI.
- `arcadery on <agent>` — Move Pan and the shepherds between `claude`, `agy`, `codex`, `grok`, `opencode`, and `vibe`.
- `arcadery check-clean` — Verify tracked files contain no private paths, secrets, or upstream Herdr files.
- `arcadery docs-check` — Verify canonical `docs/` structure, kebab-case naming, relative links/anchors, and media limits.

</details>

<details>
<summary><strong>Building &amp; Testing</strong></summary>

```sh
# Lint / static analysis
go vet -C mine .

# Run Go test suite
go test -C mine ./...

# Atomically rebuild the CLI binary
go build -C mine -o bin/new . && mv mine/bin/new mine/bin/arcadery

# Check all three Herdr UI mods
herdr-app check mods/arcadery
herdr-app check mods/arcadery-sidebar
herdr-app check mods/arcadery-dialog
```

</details>

---

## License

Arcadery is **source-available** software licensed under the **Elastic License 2.0 (`Elastic-2.0`)** — see [LICENSE](LICENSE).

- **Free to use &amp; customize:** You may freely use Arcadery locally and inside an organization (including to build your own commercial products or services), modify it, and share non-commercial modifications provided notices remain intact.
- **Commercial restrictions:** You may **not** provide Arcadery (or a derivative) to third parties as a hosted or managed service, circumvent license-key / entitlement checks, or remove/obscure license notices.
- **Commercial, OEM &amp; Revenue-Share Licensing:** Want to offer a commercial product, managed service, or paid derivative built on Arcadery? Contact **Josebeu** (`https://josebeu.com` / `https://github.com/josebeu`) for a separate commercial or revenue-share license.
- **Scope &amp; Third-Party Software:** This license applies to Arcadery, the original work by Josebeu in this repository. It does not apply to upstream files shipped by [Herdr](https://github.com/herdrdev/herdr) (Apache License 2.0); see [THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt) and [LICENSES/Apache-2.0.txt](LICENSES/Apache-2.0.txt).
- **Trademarks &amp; Contributions:** See [TRADEMARKS.md](TRADEMARKS.md) for brand rules and [CLA.md](CLA.md) for contributor terms.
