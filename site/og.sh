#!/bin/sh
# Renders docs/assets/og.png, the 1200x630 card used for link previews.
#
#   ./site/og.sh                    typographic card, no art
#   ./site/og.sh path/to/art.png    art behind the type, scrimmed on the left
#
# The art is whatever a generator returned; the type on top is set here, in the
# same family and colours as the page, so the model is never asked to draw text.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
art=${1:-"$root/docs/assets/og-source.png"}
out="$root/docs/assets/og.png"
stage="$root/.og-build"

rm -rf "$stage"
mkdir -p "$stage/assets"
cp "$root/site/og.html" "$stage/"

if [ -f "$art" ]; then
  cp "$art" "$stage/assets/og-source.png"
else
  echo "no art at $art, rendering the card without it"
fi

python3 - "$stage" "$out" <<'PY'
import sys
from playwright.sync_api import sync_playwright

stage, out = sys.argv[1], sys.argv[2]

with sync_playwright() as p:
    browser = p.chromium.launch()
    page = browser.new_page(viewport={"width": 1200, "height": 630}, device_scale_factor=1)
    page.goto(f"file://{stage}/og.html", wait_until="networkidle")
    page.wait_for_timeout(600)
    page.screenshot(path=out)
    browser.close()
PY

rm -rf "$stage"
echo "wrote $out"
