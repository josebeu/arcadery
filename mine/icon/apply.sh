#!/bin/sh
# Gives the app the Arcadery icon, the way Finder's Get Info does: a custom icon beside the program,
# which stays as it is. `apply.sh off` takes it away. An app update may too: run it again.
png="$(cd "$(dirname "$0")" && pwd)/arc.png"
[ "$1" = off ] && png=""
osascript -l JavaScript - "$png" /Applications/Herdr.app <<'JS'
ObjC.import("AppKit");
function run([png, app]) {
  const icon = png ? $.NSImage.alloc.initWithContentsOfFile(png) : $();
  if (!$.NSWorkspace.sharedWorkspace.setIconForFileOptions(icon, app, 0)) throw new Error("macOS refused to change the icon");
  return png ? "Arcadery icon set" : "Icon put back";
}
JS
