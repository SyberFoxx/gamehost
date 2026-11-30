#!/bin/sh
# Stages the landing page into one directory: the page itself plus the captures
# it references, which live in docs/assets next to the readme.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
out=${1:-"$root/.site-build"}

rm -rf "$out"
mkdir -p "$out/assets"

cp "$root/site/index.html" "$root/site/styles.css" "$root/site/main.js" "$out/"

# Only the files the page references. The og source art stays out of the
# deployed directory; it is a source, not an asset the site serves.
for asset in panel.png og.png demo-lobby.gif demo-install.gif demo-control.gif; do
  cp "$root/docs/assets/$asset" "$out/assets/"
done

echo "staged $out"
