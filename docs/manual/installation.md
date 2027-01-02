# Installation

Arcadery runs on top of the [Herdr](https://herdr.dev) desktop app ([herdrdev/herdr-app](https://github.com/herdrdev/herdr-app)), pairing a native Herdr layout and JavaScript/GPUI mods with a zero-dependency Go CLI (`arcadery`).

## Prerequisites

- **Herdr desktop app** installed and opened at least once so its config folder exists (`~/.config/herdr-app` on macOS/Linux, `%USERPROFILE%\.config\herdr-app` on Windows).
- **Go toolchain** (`go` 1.26+) to compile the helper binary `mine/bin/arcadery`.
- **Git** (`git`) for project worktrees, history, and safe rollbacks.
- **At least one supported AI coding harness CLI** installed and signed in:
  - Claude Code (`claude`)
  - Antigravity (`agy`)
  - Codex (`codex`)
  - Grok Build (`grok`)
  - OpenCode (`opencode`)
  - Mistral Vibe (`vibe`; runs Pan and the shepherds, not Pipeline steps)

## Get Arcadery

Clone the repository and place Arcadery into Herdr's config folder. Existing `settings.json` and `keys.json` files are backed up first so you never lose prior Herdr settings.

### macOS & Linux

```sh
git clone https://github.com/josebeu/arcadery.git /tmp/arcadery
mkdir -p ~/.config/herdr-app
for f in settings.json keys.json; do
  [ -f "$HOME/.config/herdr-app/$f" ] && cp "$HOME/.config/herdr-app/$f" "$HOME/.config/herdr-app/$f.bak"
done
for item in README.md CHANGELOG.md LICENSE LICENSES CLA.md TRADEMARKS.md THIRD-PARTY-NOTICES.txt settings.json backgrounds docs layouts mine mods themes; do
  cp -R "/tmp/arcadery/$item" ~/.config/herdr-app/
done
# Install macOS cmd-* bindings on macOS only (keeps Herdr's native ctrl-* bindings on Linux)
[ "$(uname -s)" = "Darwin" ] && cp /tmp/arcadery/keys.json ~/.config/herdr-app/keys.json
```

> **Tip (git-tracked install):** If you want git-based rollbacks, `arcadery check-clean`, and the automatic rebuild hook below inside `~/.config/herdr-app`, copy `/tmp/arcadery/.git` (or initialize a local repo after copying) while keeping `.gitignore` in place so Herdr runtime state stays untracked.

### Windows (PowerShell)

```powershell
git clone https://github.com/josebeu/arcadery.git "$env:TEMP\arcadery"
$dst = "$env:USERPROFILE\.config\herdr-app"
New-Item -ItemType Directory -Force -Path $dst | Out-Null
foreach ($f in @("settings.json", "keys.json")) {
  if (Test-Path "$dst\$f") { Copy-Item "$dst\$f" "$dst\$f.bak" -Force }
}
foreach ($item in @("README.md","CHANGELOG.md","LICENSE","LICENSES","CLA.md","TRADEMARKS.md","THIRD-PARTY-NOTICES.txt","settings.json","backgrounds","docs","layouts","mine","mods","themes")) {
  Copy-Item -Recurse -Force "$env:TEMP\arcadery\$item" "$dst\"
}
```

## Build the CLI Binary

Build `mine/bin/arcadery` atomically so any running session never sees a half-written executable:

### macOS & Linux

```sh
cd ~/.config/herdr-app
go test -C mine -timeout 30m ./...
go build -C mine -trimpath -ldflags="-s -w -X main.buildVersion=$(git describe --tags --always 2>/dev/null || echo v1.2.0)" -o bin/new .
mv mine/bin/new mine/bin/arcadery
./mine/bin/arcadery version
```

### Windows (PowerShell — Single-Harness without Admin Rights)

Arcadery runs **Single-Harness** (`solo`) natively on Windows with Herdr and Claude Code without admin privileges or symlinks:

```powershell
cd "$env:USERPROFILE\.config\herdr-app"
go test -C mine -timeout 30m ./...
go build -C mine -trimpath -ldflags="-s -w -X main.buildVersion=v1.2.0" -o bin\arcadery.exe .
.\mine\bin\arcadery.exe version
```

## Initialize & Connect Harnesses

1. **Scaffold Pan's workspace** (idempotent — never overwrites existing files and creates zero symlinks):

   ```sh
   ./mine/bin/arcadery init
   ```

2. **Connect harness status lines and managed skills** (copies managed skills into `~/.claude/skills` tracked by `mine/skills-manifest.json` without touching pre-existing user or company skills, and configures status lines for Claude Code and Antigravity):

   ```sh
   ./mine/bin/arcadery connect
   ```

   To restore previous status lines and remove only Arcadery's manifest-tracked skill copies:

   ```sh
   ./mine/bin/arcadery disconnect
   ```

3. **Switch to the Arcadery layout** inside Herdr (`layouts/arcadery.json`) and verify all three mods pass checks:

   ```sh
   herdr-app check mods/arcadery
   herdr-app check mods/arcadery-sidebar
   herdr-app check mods/arcadery-dialog
   ```

## Optional: Automatic Git Rebuild Hook

To rebuild `mine/bin/arcadery` automatically whenever `mine/*.go`, `mine/go.mod`, or `mine/go.sum` change on `main` (without touching worktrees or non-`main` branches):

```sh
git -C ~/.config/herdr-app config core.hooksPath ~/.config/herdr-app/mine/hooks
```

To disable the hook later:

```sh
git -C ~/.config/herdr-app config --unset core.hooksPath
```

## Next Steps

Continue to [Getting Started](getting-started.md) to onboard your first project with Pan's Setup Wizard.
