#!/bin/sh
# Gives the macOS app the Arcadery icon and bundle name (/Applications/Arcadery.app) so Dock hover,
# Finder, and Spotlight show "Arcadery" without touching anything inside the signed bundle Contents/.
# `apply.sh off` restores /Applications/Herdr.app, the CLI symlink, and the original icon.
# An app update may reset the name or icon: run it again.
set -eu

HERDR_APP="/Applications/Herdr.app"
ARCADERY_APP="/Applications/Arcadery.app"
CLI_LINK="$HOME/.local/bin/herdr-app"
LSREGISTER="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
PNG="$(cd "$(dirname "$0")" && pwd)/arc.png"

set_icon() {
  osascript -l JavaScript - "$1" "$2" <<'JS'
ObjC.import("AppKit");
function run([png, app]) {
  const icon = png ? $.NSImage.alloc.initWithContentsOfFile(png) : $();
  if (!$.NSWorkspace.sharedWorkspace.setIconForFileOptions(icon, app, 0)) {
    throw new Error("macOS refused to change the icon for " + app);
  }
  return png ? "Arcadery icon set" : "Icon put back";
}
JS
}

update_cli_link() {
  target="$1/Contents/MacOS/Herdr"
  if [ -L "$CLI_LINK" ]; then
    cur="$(readlink "$CLI_LINK")"
    case "$cur" in
      "$HERDR_APP/Contents/MacOS/Herdr"|"$ARCADERY_APP/Contents/MacOS/Herdr")
        ln -sfn "$target" "$CLI_LINK"
        ;;
    esac
  fi
}

refresh_ls() {
  [ -x "$LSREGISTER" ] && "$LSREGISTER" -f "$1" >/dev/null 2>&1 || true
}

if [ "${1:-}" = "off" ]; then
  if [ -d "$ARCADERY_APP" ] && [ -d "$HERDR_APP" ]; then
    echo "Both $ARCADERY_APP and $HERDR_APP exist; resolve manually before reverting." >&2
    exit 1
  fi
  if [ -d "$ARCADERY_APP" ]; then
    set_icon "" "$ARCADERY_APP"
    mv "$ARCADERY_APP" "$HERDR_APP"
  elif [ -d "$HERDR_APP" ]; then
    set_icon "" "$HERDR_APP"
  else
    echo "Neither $ARCADERY_APP nor $HERDR_APP found." >&2
    exit 1
  fi
  update_cli_link "$HERDR_APP"
  refresh_ls "$HERDR_APP"
  echo "Restored $HERDR_APP (quit and reopen the app to refresh the Dock)"
  exit 0
fi

if [ -d "$HERDR_APP" ] && [ -d "$ARCADERY_APP" ]; then
  echo "Both $HERDR_APP and $ARCADERY_APP exist; resolve manually." >&2
  exit 1
fi
if [ -d "$HERDR_APP" ]; then
  mv "$HERDR_APP" "$ARCADERY_APP"
elif [ ! -d "$ARCADERY_APP" ]; then
  echo "Neither $HERDR_APP nor $ARCADERY_APP found." >&2
  exit 1
fi

update_cli_link "$ARCADERY_APP"
set_icon "$PNG" "$ARCADERY_APP"
refresh_ls "$ARCADERY_APP"
echo "Applied Arcadery name and icon to $ARCADERY_APP (quit and reopen the app to refresh the Dock)"
