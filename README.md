# Arcadery

Arcadery is an agentic delivery workspace and orchestration layer built on top of the [Herdr](https://github.com/herdr-dev) desktop app, by **Josebeu**.

It pairs a native Herdr layout and JavaScript/GPUI mods with a Go CLI helper that manages roadmaps, isolated agent workflows, review/test gates, cost guardrails, and live status views.

## Core Concepts

- **Pan** — The always-on assistant that looks after Arcadery itself (`mine/jack/`), backed by a file-edit guard (`mine/guard.go`) keeping edits inside the Arcadery config folder and memory roots.
- **Shepherds** — Project-scoped orchestrating agents that plan versions, answer Barrage checkpoints, read passed reviews, and handle merge/deploy/live-check steps.
- **Barrage** — The automated release runner (`workflow`) that drives a version through **Build → Review → Test** in isolated git worktrees, sizing review depth and effort to risk and stopping on scope, correction, or token caps.
- **Flow** — The full-width pipeline diagram tab inside Herdr showing the delivery stages, active harnesses/models, effort and isolation rules, and current version progress.

## Repository Layout

| Path | Description |
| --- | --- |
| [mine/](mine/) | Go CLI helper (`workflow`, `roadmap`, `flow`, `ask`, `on`, Pan launcher, guard hook, token tracking, tests) |
| [mods/mine/](mods/mine/) | Main Herdr UI mods (Roadmap, Barrage diagram, Flow tab, Runner controls, Pan card, status line) |
| [mods/mine-side/](mods/mine-side/) | Sidebar mod for spaces and agents |
| [layouts/mine.json](layouts/mine.json) | The Arcadery Herdr window layout |
| [mine/skills/](mine/skills/) | Agent workflow skills (`build-spec`, `adversarial-review`, `test-as-user`, `plan-version`, `groom-version`, `retro`, etc.) |
| `mine/jack/` | Arcadery's own roadmap and Pan's working directory |
| `mine/bin/jackery` | Built CLI binary (gitignored; rebuilt atomically into place) |

## CLI Commands

Run via `mine/bin/jackery` (referred to below as `arcadery`):

- `arcadery roadmap show <version> [--folder <path>]` — Show specs, proofs, risk, and touches for a version.
- `arcadery workflow <version> [--folder <path>]` — Run or continue Barrage for a version.
- `arcadery workflow status [--folder <path> ...]` — Print JSON status of active and stopped runs.
- `arcadery workflow stop <version> [--folder <path>]` — Stop a live runner without touching its sessions or worktrees.
- `arcadery workflow dismiss <version> [--folder <path>]` — Remove a stopped runner file.
- `arcadery flow` — Inspect live pipeline routing, harnesses, models, and isolation rules.
- `arcadery ask` — Query or manage pending decisions waiting on the user.
- `arcadery on <agent>` — Move Pan and the shepherds between `claude`, `agy` (Antigravity), `codex`, `grok`, and `opencode`.

## Building & Testing

```sh
# Lint / static analysis
go vet -C mine .

# Run Go test suite
go test -C mine ./...

# Atomically rebuild the CLI binary
go build -C mine -o bin/jackery.new . && mv mine/bin/jackery.new mine/bin/jackery

# Check the Herdr UI mods
herdr-app check mods/mine
```

## License

Arcadery is **source-available** software licensed under the **Elastic License 2.0 (`Elastic-2.0`)** — see [LICENSE](LICENSE).

- **Free to use & customize:** You may freely use Arcadery locally and inside an organization (including to build your own commercial products or services), modify it, and share non-commercial modifications provided notices remain intact.
- **Commercial restrictions:** You may **not** provide Arcadery (or a derivative) to third parties as a hosted or managed service, resell it commercially, or circumvent license-key / entitlement checks.
- **Commercial, OEM & Revenue-Share Licensing:** Want to offer a commercial product, managed service, or paid derivative built on Arcadery? Contact **Josebeu** (`https://josebeu.com` / `https://github.com/josebeu`) for a separate commercial or revenue-share license.
- **Scope & Third-Party Software:** This license applies to Arcadery, the original work by Josebeu in this repository. It does not apply to upstream files shipped by [Herdr](https://github.com/herdrdev/herdr) (Apache License 2.0); see [THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt) and [LICENSES/Apache-2.0.txt](LICENSES/Apache-2.0.txt).
- **Trademarks & Contributions:** See [TRADEMARKS.md](TRADEMARKS.md) for brand rules and [CLA.md](CLA.md) for contributor terms.
