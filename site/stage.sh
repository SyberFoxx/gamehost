#!/bin/sh
# Stages the landing page into one directory: the page itself plus the captures
# it references, which live in docs/assets next to the readme.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
out=${1:-"$root/.site-build"}

rm -rf "$out"
mkdir -p "$out/assets"

cp "$root/site/index.html" "$root/site/styles.css" "$root/site/main.js" "$out/"
cp "$root"/docs/assets/*.png "$out/assets/"
cp "$root"/docs/assets/*.gif "$out/assets/"

echo "staged $out"
