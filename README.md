<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/media/readme/hero-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/media/readme/hero-light.svg">
  <img alt="Arcadery — Herdr on steroids, an opinionated Oh My Herdr" src="docs/media/readme/hero-dark.svg" width="100%">
</picture>

<br>

**Arcadery** is an agentic delivery workspace and orchestration layer built on top of the [Herdr](https://herdr.dev) desktop app ([herdrdev/herdr-app](https://github.com/herdrdev/herdr-app)).

Think of it as **Herdr on steroids** — a hypothetical, opinionated **Oh My Herdr** built for structured software and AI engineering: SDLC-native, spec-driven, harness-agnostic, bring-your-own-skills, extendable, and customizable.

<p>
  <a href="docs/README.md"><strong>Documentation</strong></a> ·
  <a href="docs/manual/installation.md"><strong>User Manual</strong></a> ·
  <a href="docs/guides/first-run-setup.md"><strong>Walkthrough Guides</strong></a> ·
  <a href="#delivery-modes"><strong>Delivery Modes</strong></a> ·
  <a href="#standards-rfcs--research-sources"><strong>Standards &amp; Sources</strong></a> ·
  <a href="#reference"><strong>CLI &amp; Build</strong></a> ·
  <a href="#license"><strong>License</strong></a>
</p>

<!-- Reserved for 1.2.0 ARC-212 native GitHub Actions workflow status badge strip -->

</div>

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

## Built for Real Engineering Loops

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>SDLC-Native &amp; Spec-Driven</h3>
      Every version moves through 7 deterministic stages (<strong>Plan &rarr; Build &rarr; Review &rarr; Test &rarr; Ship &rarr; Live &rarr; Retro</strong>) backed by RFC 2119 requirements, <code>GIVEN/WHEN/THEN</code> proofs, and Definitions of Done — in SemVer or opt-in Jira mode.
    </td>
    <td width="50%" valign="top">
      <h3>Harness-Agnostic (BYO Harness)</h3>
      Run Claude Code, Antigravity, Codex, Grok Build, or OpenCode. Switch Pan and every shepherd together from the bottom bar as rate limits move, carrying context along automatically.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>Bring Your Own Skills + Skill Audit</h3>
      Attach Project, Global, or Arcadery skills per step from Delivery without modifying any original <code>SKILL.md</code> file. Preview before/after diffs, inspect experimental Skill Audit badges, and confirm config-hash-keyed Start risk warnings.
    </td>
    <td width="50%" valign="top">
      <h3>Native GPUI + Zero-Dependency Go</h3>
      Built from a native Herdr layout, JavaScript/GPUI mods, Umbra 2.1.1 contrast discipline, and a stdlib-only Go CLI helper — fast, mouse-first, symlink-free on Windows, and cleanly reversible with git.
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

Right-click any mode label in the UI (or open **Mode names** in the sidebar) to rename modes to fit your team while keeping canonical `roadmap.json` slugs intact.

| Mode (Default Label) | Canonical Slug | Execution Model |
| --- | --- | --- |
| **Pipeline** | `barrage` | Deterministic Go runner (`arcadery workflow`) driving isolated git worktrees, per-step harness/model routing, automatic session cleanup, and hard correction caps. |
| **Multi-Harness** | `flock` | Project shepherd opens a separate live session per step on each step's configured harness (`/deliver`), records verdicts with `arcadery roadmap worked`, and ships. |
| **Single-Harness** | `solo` | One harness (Claude Code or Antigravity) runs every step inside the shepherd's session with fresh review subagents (`/solo`). Runs natively on Windows without admin rights or symlinks. |

---

## Themes (Umbra 2.1.1)

Switch anytime from the sidebar **Theme** button. Light themes are intentionally dimmed and verified against contrast targets (`TestLightThemesRead`).

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <img src="mods/arcadery/themes/umbra.png" alt="Umbra dark theme" width="100%"><br>
      <strong>Umbra</strong><br>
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

## Standards, RFCs &amp; Research Sources

Arcadery separates what is **actively enforced today (v1.0.0)** from what is **planned for v1.2.0 CI &amp; compliance automation**. Full inventory and citations: [docs/manual/standards-and-sources.md](docs/manual/standards-and-sources.md).

- **Matched today (v1.0.0):** **RFC 2119 &amp; RFC 8174** requirement keywords, **Given-When-Then (BDD / Gherkin)** proofs + **Definition of Done**, **SemVer 2.0.0** (+ opt-in Jira Epic/Story hierarchy), **RFC 3339** UTC timestamps, **Keep a Changelog** release gating, **Umbra Design System v2.1.1** &amp; WCAG contrast targets (`7:1` / `5:1` / `4.5:1` / `3:1`), **SPDX** (`Elastic-2.0`, `Apache-2.0` + §4(b) modification notices), and open **`SKILL.md`** Agent Skills format.
- **Planned for v1.2.0 (CI &amp; Release Automation):** REUSE/SPDX CLI gate, DCO (`Signed-off-by`) + repo-local CLA check, OpenSSF Scorecard (GitHub-local SARIF), CodeQL + `govulncheck` + Gitleaks, reproducible Go builds, CycloneDX SBOMs, OpenVEX (EU CRA readiness), and native GitHub Artifact Attestations.
- **Research &amp; Inspiration:** Anthropic Engineering (**Harness Design for Long-Running Apps**), **Unhobbling Agent Harnesses**, multi-agent harness papers (arXiv `2604.21282`, `2602.17875`, `2604.19049`), EveryInc `compound-engineering-plugin` (`ce-code-review`), `mattpocock/skills`, `genkovich/sdd`, O'Reilly / Eisele on spec sizing, Arcadery's own adversarial-review empirical benchmark (`ARC-039`), [Herdr](https://github.com/herdrdev/herdr), and the **Umbra Design System** (`umbra-sh/design-system`).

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
| `mine/pan/` | Pan's working directory and Arcadery's own roadmap |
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

## Disclaimer

Arcadery is a self-evolving system: Arcadery is built exclusively by Arcadery, in a closed loop where each version plans, builds, reviews, tests, and ships the next. If you are against AI-built software, this is not a happy repository for you.

## License

Arcadery is **source-available** software licensed under the **Elastic License 2.0 (`Elastic-2.0`)** — see [LICENSE](LICENSE).

- **Free to use &amp; customize:** You may freely use Arcadery locally and inside an organization (including to build your own commercial products or services), modify it, and share non-commercial modifications provided notices remain intact.
- **Commercial restrictions:** You may **not** provide Arcadery (or a derivative) to third parties as a hosted or managed service, resell it commercially, or circumvent license-key / entitlement checks.
- **Commercial, OEM &amp; Revenue-Share Licensing:** Want to offer a commercial product, managed service, or paid derivative built on Arcadery? Contact **Josebeu** (`https://josebeu.com` / `https://github.com/josebeu`) for a separate commercial or revenue-share license.
- **Scope &amp; Third-Party Software:** This license applies to Arcadery, the original work by Josebeu in this repository. It does not apply to upstream files shipped by [Herdr](https://github.com/herdrdev/herdr) (Apache License 2.0); see [THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt) and [LICENSES/Apache-2.0.txt](LICENSES/Apache-2.0.txt).
- **Trademarks &amp; Contributions:** See [TRADEMARKS.md](TRADEMARKS.md) for brand rules and [CLA.md](CLA.md) for contributor terms.
