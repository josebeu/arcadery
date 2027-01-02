# CLI Reference

Arcadery's native Go CLI lives at `mine/bin/arcadery` (shown below as `arcadery`). All commands use the Go standard library only and operate atomically on JSON files.

## Setup & Harness Wiring

- `arcadery init [--json]` — Idempotently scaffold `mine/pan/ROLE.md`, `mine/pan/roadmap.json`, and `mine/leads/` from neutral starter templates without overwriting existing files or creating symlinks.
- `arcadery setup-status [--json]` — Report first-run setup state (`needsSetup`, `leadsCount`, `panReady`).
- `arcadery connect` — Configure Claude Code and Antigravity status lines (preserving and forwarding Claude Code's prior status line) and copy managed skills into `~/.claude/skills` tracked by `mine/skills-manifest.json` without touching existing user/company skills.
- `arcadery disconnect` — Restore prior status lines and remove only manifest-tracked managed skill copies.
- `arcadery version` — Print the compiled Arcadery build version (embedded via `-ldflags`, or `dev` on untagged builds).

## Pan, Shepherds & Harness Switching

- `arcadery pan` — Start Pan's persistent terminal session unless already running.
- `arcadery lead <name>` — Run a configured project shepherd (`mine/leads/<name>/`).
- `arcadery lead add <id> --project <p> --folder <dir> [--name <n>] [--kind semver|jira] [--mcp none|keep|<path>] [--model <m>] [--effort <e>] [--json]` — Scaffold a new project shepherd (`lead.json`, `ROLE.md`, `MEMORY.md`) and starter `roadmap.json` (if absent) with zero symlinks.
- `arcadery on <claude|agy|codex|grok|opencode>` — Switch Pan and all shepherds together to the chosen harness, carrying cross-harness history along via `LAST.md`.

## Roadmaps & Versions

Run inside a project folder or pass `--folder <path>`:

- `arcadery roadmap check` — Validate `roadmap.json` syntax, statuses, dependencies, and Jira/SemVer rules.
- `arcadery roadmap order [--json]` — Show which version needs which (from `after`), which can't be built side by side (from `touches`), and which may start now or why not. `--json` prints `schema`, `most` (how many may run at once), `running` and, for each open version, `needs`, `needed_by`, `clashes`, `unknown`, `start` (`ok` and `reasons`), `plan` (the same, for the Plan button) and `barrage` (why Pipeline can't start it, or empty). A version that has begun has `start.ok` false and no reasons.
- `arcadery roadmap working --json [--folder <path>]...` — Show the subagents each running Single-Harness version has at work on Claude Code, and how many are done in this step. It takes several `--folder`. See [Subagents at work](#subagents-at-work).
- `arcadery roadmap show <spec|version>` — Print one spec or an entire version without opening the full file.
- `arcadery roadmap draft "<title>" [--why <text>] [--version <v>]` — Add an idea as a draft spec.
- `arcadery roadmap move <spec> <version>` — Move a spec to another version and increment its deferral counter.
- `arcadery roadmap planning <version> [--over]` — Mark (or clear) a version as actively being planned.
- `arcadery roadmap plan-send <version> --terminal <t> --command <cmd> [--name <n>]` — Send `/plan-version` via a detached worker (`--status [--json]`, `--cancel`).
- `arcadery roadmap ready <version>` — Validate RFC 2119 requirements, `GIVEN`/`WHEN`/`THEN` proofs, Definition of Done, `solution`, `risk`, and `touches`, then mark the version ready to start.
- `arcadery roadmap stage <version> <build|review|test|ship|live|retro|done|plan> [...]` — Advance or loop back a version's lifecycle stage. `build` is refused when the version may not start, and `review`, `test` and `ship` check what it changed when another version runs or shipped beside it: see [Versions side by side](#versions-side-by-side) (`--way flock|solo`, `--commit <sha>`, `--why <text>`, `--again`, `--pr <url>`, `--session <id>`).
- `arcadery roadmap rollback <version> --why <text> [--again]` — Roll back a `live`, `retro`, or `current` release back to `build`.
- `arcadery roadmap worked <version> --session <id>|--mark "<text>" --skill <s> --model <m> [--harness <h>] [--reviewer <id>] [--verdict "<word> <sha>"] [--mode code]` — Record session provenance, verdict, and token totals on the current stage.
- `arcadery roadmap takeover <version>` — Hand over a failed Pipeline run to Single-Harness (`solo`) once.
- `arcadery roadmap waiting <version> "<reason>"` — Flag a version as waiting on a human action.
- `arcadery roadmap harness [<step> <agent|default>]` — Inspect or configure per-step harness routing.
- `arcadery roadmap answer <version> <go|stop> "<text>"` — Answer a running Pipeline checkpoint.
- `arcadery roadmap tokens` — Backfill missing step token counts from harness transcripts.

### Versions side by side

Two versions of a project may run at once. `arcadery roadmap stage <v> build`, `arcadery workflow <v>` and the Start button all follow the same rule, and there is no override. A version may start when:

- everything it needs (`after`) has shipped;
- it changes nothing that a running version changes. Files and folders in `touches` are compared without regard to case; `database`, `sign-in` and `design` count as one thing each. An entry that can't be read as a file or folder, or a spec without `touches`, counts as a clash;
- neither it nor a running version has a spec with `risk` high or with `database` in `touches`: such a version is built alone;
- fewer than two versions run, and the project uses git when it would be the second. A version runs from its build until it reaches retro.

Only one Pipeline version runs in a project at a time.

The Plan button is off, and its order is refused, for the same reasons as Start, with two exceptions that planning itself settles: that the version isn't ready, or doesn't say itself what it touches.

Files that every version adds a few lines to, like a changelog, go in `shared_files` at the top of `roadmap.json`: a list of exact paths from the repository's root, no folders or patterns. They never count as a clash.

While another version runs, or has shipped beside this one:

- `stage <v> review` needs `--commit <sha>`. At review and test, Arcadery lists the files that commit changed since its branch left the default branch, and refuses when one is outside the version's `touches` or belongs to another running version.
- After another version shipped, review, test and ship need a commit that holds the newest default branch. `stage <v> review --commit <new sha> --why "took in <other>"` starts a new review in the same round.
- Versions ship one at a time and in number order. Ship fetches the default branch first and is refused when that fails.

### Subagents at work

`arcadery roadmap working --json` reads Claude Code's own files: the transcripts, `.meta.json` files and workflow journals of the session that leads the version. Anthropic doesn't document their shape and may change it. What can't be read is skipped, `known` is false when nothing can be said, and the panels then show what they show without it. Only each agent's short description is printed, and it is hidden when it looks like it holds a secret.

## Per-Step Skill Config, Audit & Auto-map

- `arcadery steps <list|get|set|reset|audit|risks|ack> [--folder <dir>] [--json]` — Inspect and configure per-project workflow steps (`--scope repo|local`), run experimental Skill Audit, list Start risk warnings, and record/clear config-hash-keyed acknowledgments (`steps ack --folder <f> --step <s> --risk <id> --hash <sha> [--unack]`).
- `arcadery automap-run --folder <f> [--no-preview] [--scope repo|local] [--harness <h>] [--state <file>] [--json]` — Run the bounded 5-pass (2 consecutive clean passes) skill auto-mapping and guardrail hardening loop.
- `arcadery automap-cancel --folder <f> [--json]` — Abort an active Auto-map run and roll back uncommitted temporary changes.

## Delivery Modes, Pipeline & Flow

- `arcadery mode [barrage|pipeline|flock|multi-harness|solo|single-harness]` — Print or set the global delivery mode (`mine/mode`).
- `arcadery dynamic [on|off]` — Print or set the global Claude Code dynamic workflows switch (`mine/dynamic-workflows`, Single-Harness only; applies to Claude Code sessions started or resumed afterwards).
- `arcadery mode labels [--json]` — Print effective UI display names, defaults, and custom flags.
- `arcadery mode label <barrage|flock|solo> <new-label> | --reset | --reset-all [--json]` — Customize or reset UI mode display names in `mine/pan/config.json`.
- `arcadery workflow <version> [--folder <project>]` — Start or continue a Pipeline (`barrage`) run (`workflow status`, `workflow stop <v>`, `workflow dismiss <v>`).
- `arcadery flow` — Print live pipeline stage routing, harnesses, models, effort levels, and isolation rules.

## Evidence for Reviews

A reviewer that can only read gets a snapshot of a commit and the host-only checks as evidence. The skills `solo`, `deliver` and `adversarial-review` use these commands.

- `arcadery evidence snapshot --repo <dir> --commit <sha> [--base <ref>] [--out <dir>] [--json]` — Copy one commit into `<out>/repo` with `<out>/diff.patch`, with no network, no hooks or filters, and no submodule URLs from the commit. `--json` prints the `dir` to give a reviewer.
- `arcadery evidence run --repo <dir> --commit <sha> --out <dir> --name <id> --category <unit|gui-ipc|process|loopback|live-probe> [--timeout <duration>] [--probe-bool <label>=<true|false>]... -- <cmd> [args...]` — Run a check on the clean commit into its own folder, keeping its exit code, log and hash in `evidence.json`.
- `arcadery evidence attach --repo <dir> --commit <sha> --out <dir> --name <id> --file <path> [--category artifact]` — Add a file, such as a markdown table, to the evidence folder.
- `arcadery evidence verify --dir <dir> --commit <sha> [--json]` — Check that the folder is whole, unchanged and for exactly this commit.
- `arcadery evidence show --dir <dir> --commit <sha> [--name <id>] [--full]` — Print the checks for a reviewer. Each log is fenced as untrusted data and cut to its last 64 KiB unless `--full`.
- `arcadery evidence prune [--max-age <duration>] [--json]` — Remove `arcadery-review-*` snapshot folders in the temp directory older than 24 hours, or older than `--max-age`.
- `arcadery roadmap worked <version> --evidence <dir>` — With `--session` or `--mark`, on a `PASS <commit>` at review: verify the folder for that commit and record its `evidence_digest`, never its path or logs. Optional until 1.4.2.

## Decisions, Visibility & Utilities

- `arcadery ask "<question>" [--why "<context>"] [--many] [--version <v>] --best "<opt>: <detail>" --option "<opt>: <detail>" [--and "..."]` — Present 1–4 structured multiple-choice questions to the user in Arcadery (`ask --list`, `ask --drop <id>`).
- `arcadery prompts [--days N] [--fresh]` — Report 7-day average/median prompt size and cache-hit percentage per harness as JSON.
- `arcadery preview <checkout> --panel <roadmap|delivery|overview> [--width <px>] [--do "<action>"]... [--shot <file.png>] [--roadmap <file>] [--run <file> [--alive]] [--asks <file>] [--mode <way>] [--keep]` — Open an isolated preview window against a checkout and capture screenshots without affecting live sessions. `--do "agents <n>"` puts made-up subagents to work on the running version whose step names the session `preview`.
- `arcadery open <https://...> | --app <name>` — Open an `http(s)` URL (or macOS application).
- `arcadery export-clean <dir>` — Build a standalone clean git repository free of personal state, lead data, and Herdr-shipped files. It refuses, and writes nothing, when a file still has the name of one of your own projects or shepherds.
- `arcadery check-clean [dir]` — Verify tracked files contain required legal notices and zero private home paths, personal lead/runtime files, secrets, or Herdr-shipped files.
- `arcadery docs-check [dir]` — Validate the canonical `docs/` structure, lowercase kebab-case filenames, relative links and `#fragment` anchors (Markdown headings and HTML `id` attributes), image URL policy, PNG size (`<= 1 MB`), and WebP headers/size (`<= 2 MB`).
