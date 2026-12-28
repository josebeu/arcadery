# Troubleshooting

Practical fixes for the most common issues when running or updating Arcadery.

## A UI Panel Shows an Error or Blank Area

When Herdr cannot load a mod, it writes a `<name>.error` file beside the mod.

1. Check all three Arcadery mods from `~/.config/herdr-app`:

   ```sh
   herdr-app check mods/arcadery
   herdr-app check mods/arcadery-sidebar
   herdr-app check mods/arcadery-dialog
   herdr-app status
   ```

2. Inspect any `*.error` file in `mods/arcadery/`, `mods/arcadery-sidebar/`, or `mods/arcadery-dialog/` and fix the reported line. Herdr reloads mods automatically once fixed.

## A Version Stays Stuck on "Planning"

Normally `mods/arcadery/planning.js` clears stale planning marks automatically (even while the window is hidden) once a shepherd leaves the work. If a planning mark remains after a crash or interrupted session:

```sh
arcadery roadmap planning <version> --over --folder /path/to/project
```

If an in-flight `Plan` send is waiting behind unsent text in the shepherd's chat, click **Cancel** beside the hold note in the Roadmap panel (or run `arcadery roadmap plan-send <version> --cancel --folder /path/to/project`).

## Top-Left Wordmark Shows an Older Version After Rebuilding

Verify the compiled binary version first:

```sh
~/.config/herdr-app/mine/bin/arcadery version
```

If it still prints an older version or `dev`, rebuild atomically with `-ldflags` (see [Installation](installation.md)). Arcadery refreshes the cached wordmark version automatically on mod load and every 60 seconds while visible.

## Automatic Rebuild Hook Skipped or Could Not Find `go`

`mine/hooks/rebuild.sh` only runs in the **main checkout** on branch **`main`** (never in worktrees or feature branches) and looks for `go` on `PATH`, `/opt/homebrew/bin`, and `/usr/local/go/bin`. If the hook prints that `go` is missing or compilation failed, your git commit still stands and the previous working binary stays intact — fix the Go path or compile error, then rebuild manually:

```sh
cd ~/.config/herdr-app
go build -C mine -o bin/new . && mv mine/bin/new mine/bin/arcadery
```

## Harness Rate Limits, Logins, or Missing Sessions

- **Usage limit reached:** Click another harness cell in the bottom bar (or run `arcadery on <agent>`) to move Pan and the shepherds together while keeping conversation history via `LAST.md`.
- **Pan stopped or unresponsive:** Click **Restart only** on Pan's header to resume the same conversation (`arcadery pan-restart`), or **Update and restart** for a fresh session from `HANDOFF.md`.
- **Pipeline (`barrage`) stopped:** Check the reason card in Roadmap or Delivery. Click **Continue** to resume from the exact step, or **Dismiss** to clear a stopped run file after inspecting left-open sessions.

## Windows Setup Without Admin Rights

Arcadery never requires symlinks on Windows:

- `arcadery connect` copies managed skills into `~/.claude/skills` and tracks them in `mine/skills-manifest.json` instead of symlinking.
- `arcadery init` and `arcadery lead add` scaffold plain files without symlinks.
- Use **Single-Harness** (`arcadery mode solo`) for native Windows workflows with Herdr and Claude Code.

## Safely Undoing a Bad Change

Never run `git reset --hard`, `git clean`, or `git restore .` inside `~/.config/herdr-app` — those discard your chosen theme, local notes, and untracked runtime state.

- **Uncommitted file:** `git diff <file>`, then `git restore <file>`.
- **Committed change:** `git revert <commit>` (or `git revert -m 1 <merge-commit>`), then re-check the three mods and rebuild `mine/bin/arcadery` if Go files changed.
