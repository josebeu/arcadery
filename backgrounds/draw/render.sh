#!/bin/sh
# Draws ../cloud9-N.png (sky.html) and ../dawn-N.png (dawn.html), and their small pictures for the
# Theme popup, with Chrome out of sight and a throwaway profile. The app keeps pictures by name until
# it quits: after a change raise N here, in mine/paint.go and in mods/arcadery-sidebar/themes.js.
N=2
cd "$(dirname "$0")" || exit 1
for sky in cloud9 dawn; do
  page=$sky; [ $sky = cloud9 ] && page=sky
  profile=$(mktemp -d)
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars \
    --no-first-run --user-data-dir="$profile" --force-device-scale-factor=1 --window-size=2880,1800 \
    --screenshot="$(cd .. && pwd)/$sky-$N.png" "file://$(pwd)/$page.html" 2>/dev/null
  rm -rf "$profile"
  sips -Z 360 "../$sky-$N.png" --out "../../mods/arcadery/themes/$sky-$N.png" >/dev/null
done
