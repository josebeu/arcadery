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

<p>
  <a href="https://github.com/josebeu/arcadery/actions/workflows/ci.yml"><img src="https://github.com/josebeu/arcadery/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/josebeu/arcadery/actions/workflows/privacy.yml"><img src="https://github.com/josebeu/arcadery/actions/workflows/privacy.yml/badge.svg?branch=main" alt="Privacy &amp; Secrets"></a>
  <a href="https://github.com/josebeu/arcadery/actions/workflows/codeql.yml"><img src="https://github.com/josebeu/arcadery/actions/workflows/codeql.yml/badge.svg?branch=main" alt="CodeQL &amp; govulncheck"></a>
  <a href="https://github.com/josebeu/arcadery/actions/workflows/license.yml"><img src="https://github.com/josebeu/arcadery/actions/workflows/license.yml/badge.svg?branch=main" alt="License &amp; REUSE"></a>
  <a href="https://github.com/josebeu/arcadery/actions/workflows/scorecard.yml"><img src="https://github.com/josebeu/arcadery/actions/workflows/scorecard.yml/badge.svg?branch=main" alt="OpenSSF Scorecard"></a>
  <a href="https://github.com/josebeu/arcadery/actions/workflows/workflow-lint.yml"><img src="https://github.com/josebeu/arcadery/actions/workflows/workflow-lint.yml/badge.svg?branch=main" alt="Workflow Security Lint"></a>
  <a href="https://github.com/josebeu/arcadery/actions/workflows/governance.yml"><img src="https://github.com/josebeu/arcadery/actions/workflows/governance.yml/badge.svg?branch=main" alt="Governance, DCO &amp; CLA"></a>
  <a href="https://github.com/josebeu/arcadery/actions/workflows/docs.yml"><img src="https://github.com/josebeu/arcadery/actions/workflows/docs.yml/badge.svg?branch=main" alt="Docs Validation"></a>
</p>

</div>

> [!IMPORTANT]
> **Beta — Self-evolving, closed-loop software:** Arcadery is currently in **Beta** and not yet feature-complete. Its long-term direction is a recursive self-improving (RSI) engineering system — in the spirit of AlphaEvolve and next-generation self-evolving harnesses (Harness2) — built exclusively by Arcadery in a closed loop where each version plans, builds, reviews, tests, and ships the next. If you are against AI-built software, this is not a happy repository for you.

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
- At least one supported AI coding harness CLI: **Claude Code** (`claude`), **Antigravity** (`agy`), **Codex** (`codex`), **Grok Build** (`grok`), or **OpenCode** (`opencode`)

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
go build -C mine -trimpath -ldflags="-s -w -X main.buildVersion=v1.2.0" -o bin/new .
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
      Run Claude Code, Antigravity, Codex, Grok Build, or OpenCode. Switch Pan and every shepherd together from the bottom bar as usage limits shift, carrying conversation context along automatically.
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

Arcadery enforces core engineering standards in its native Go helper (**v1.0+**) and automated GitHub Actions CI, security, compliance, and provenance gates (**v1.2.0+**, zero external accounts). Full detail: [docs/manual/standards-and-sources.md](docs/manual/standards-and-sources.md).

### Standards &amp; RFCs Matched Today (v1.0+)

- [RFC 2119](https://datatracker.ietf.org/doc/html/rfc2119) &amp; [RFC 8174](https://datatracker.ietf.org/doc/html/rfc8174) — Mandatory uppercase requirement keywords (`MUST`, `MUST NOT`, `SHOULD`, `MAY`) enforced by `arcadery roadmap ready`.
- [Gherkin / Given-When-Then (BDD)](https://cucumber.io/docs/gherkin/reference/) — Mandatory uppercase `GIVEN`, `WHEN`, and `THEN` verifiable acceptance scenarios plus `Definition of Done` on every ready spec.
- [Semantic Versioning 2.0.0](https://semver.org/) — Version ordering and tag gating (`vX.Y.Z`), alongside opt-in Jira Epic/Story (`story/<KEY>`) workflows.
- [RFC 3339](https://datatracker.ietf.org/doc/html/rfc3339) — Strict UTC timestamps across stage history, planning marks, Ask records, and runner state.
- [Keep a Changelog](https://keepachangelog.com/) — Human-readable `CHANGELOG.md` headings verified before closing SemVer releases.
- [WCAG 2.1 Contrast Guidelines](https://www.w3.org/WAI/WCAG21/Understanding/contrast-minimum.html) — Verified contrast targets (`7:1` body/muted, `5:1` accents, `4.5:1` light-theme terminal `minimum_contrast`, `3:1` control edges via `TestLightThemesRead`).
- [SPDX License Identifiers](https://spdx.org/licenses/) ([Elastic-2.0](https://spdx.org/licenses/Elastic-2.0.html), [Apache-2.0](https://spdx.org/licenses/Apache-2.0.html), [OFL-1.1](https://spdx.org/licenses/OFL-1.1.html)) — Machine-readable license files, `REUSE.toml`, `THIRD-PARTY-NOTICES.txt`, `CLA.md`, `TRADEMARKS.md`, and Apache-2.0 §4(b) modification notices verified by `TestCleanExportAndCheck`.
- [Agent Skills Open Format](https://agentskills.io/) — Portable `SKILL.md` skills synced across harnesses without modifying original user or company skill files.

### Active CI, Security, Compliance &amp; Provenance Gates (v1.2.0+)

- [REUSE Specification](https://reuse.software/spec/) — Automated SPDX license and copyright linting (`license.yml`, `REUSE.toml`, `LICENSES/OFL-1.1.txt`) plus Go stdlib-only and bundled font checks.
- [Developer Certificate of Origin (DCO)](https://developercertificate.org/) — Repo-local `Signed-off-by` trailer, verbatim `CLA.md` PR verification, and legal/notice checks (`governance.yml`).
- [OpenSSF Scorecard](https://scorecard.dev/) — GitHub-local SARIF analysis (`scorecard.yml`, `publish_results: false`) paired with `actionlint`, `zizmor`, and 40-hex SHA-pinning enforcement (`workflow-lint.yml`) plus Dependabot 7-day cooldown (`.github/dependabot.yml`).
- [GitHub CodeQL](https://codeql.github.com/), [govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck), and [Gitleaks](https://github.com/gitleaks/gitleaks) — Static analysis (`go` + `javascript-typescript`), Go symbol-level vulnerability SARIF (`codeql.yml`), and secret/privacy scanning (`privacy.yml`, `.gitleaks.toml`).
- [CycloneDX SBOM](https://cyclonedx.org/), [OpenVEX](https://openvex.dev/), [EU Cyber Resilience Act (CRA)](https://digital-strategy.ec.europa.eu/en/policies/cyber-resilience-act), and [GitHub Artifact Attestations](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations) — Bit-for-bit reproducible Go builds (`-trimpath`, `-buildvcs=false`, `-buildid=`, `CGO_ENABLED=0`), `security/openvex.json`, `SHA256SUMS.txt`, CycloneDX 1.5 SBOMs, and native provenance attestations (`release.yml`).
- **Cross-Platform CI &amp; Documentation Validation** — 3-OS Go matrix (`ubuntu-latest`, `macos-latest`, `windows-latest`) + JS/JSON mod validation (`ci.yml`) and deterministic docs/link/media validation (`arcadery docs-check`, `docs.yml`).

### Research, Decisions &amp; Inspiration

- [Anthropic Engineering — Harness Design for Long-Running Application Development](https://www.anthropic.com/engineering/harness-design-long-running-apps) — Shaped Arcadery's deterministic stage gating, independent evaluation, and file-based handover discipline.
- [Unhobbling Agent Harnesses](https://claude.dev/blog/unhobbling-agent-harnesses) — Guided per-step minimal isolation so workers load only the skills and MCP tools their step needs.
- [arXiv:2604.21282 — Strategic Heterogeneous Multi-Agent Architecture for Cost-Effective Code Vulnerability Detection](https://arxiv.org/abs/2604.21282) — Multi-angle expert analysis paired with low-cost adversarial verification.
- [arXiv:2602.17875 — MultiVer: Zero-Shot Multi-Agent Vulnerability Detection](https://arxiv.org/abs/2602.17875) — Multi-dimensional review ensembles and precision/recall trade-offs.
- [arXiv:2604.19049 — Refute-or-Promote: An Adversarial Stage-Gated Multi-Agent Review Methodology](https://arxiv.org/abs/2604.19049) — Adversarial disprover stage gating before escalating findings.
- [EveryInc/compound-engineering-plugin](https://github.com/EveryInc/compound-engineering-plugin) — Multi-angle review and compounding post-release learning loops.
- [mattpocock/skills](https://github.com/mattpocock/skills) — Atomic, composable engineering and review skills.
- [genkovich/sdd](https://github.com/genkovich/sdd) — Gated spec-driven development with test-first execution.
- [Herdr](https://herdr.dev) ([herdrdev/herdr](https://github.com/herdrdev/herdr), [herdrdev/herdr-app](https://github.com/herdrdev/herdr-app)) — The native Rust/GPUI desktop agent host Arcadery extends.
- **Arcadery Empirical Review Benchmark (`ARC-039`)** — Measured 5-angle adversarial review + disprover against a single reviewer (5/5 bugs caught at ~10.6x token ratio on small single-file diffs), driving Arcadery's risk-scaled review policy.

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
- `arcadery on <agent>` — Move Pan and the shepherds between `claude`, `agy`, `codex`, `grok`, and `opencode`.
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
