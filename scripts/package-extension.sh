#!/bin/sh
# Packs the Firefox extension for signing on addons.mozilla.org:
# dist/govault-firefox-<version>.zip, with manifest.json at the top and
# without tests or notes. See extension/firefox/README.md.
set -eu

cd "$(dirname "$0")/../extension/firefox"
version=$(sed -n 's/^  "version": "\([^"]*\)".*/\1/p' manifest.json)
out="../../dist/govault-firefox-${version}.zip"
mkdir -p ../../dist
rm -f "$out"
zip -q -r -X "$out" manifest.json _locales icons *.js *.html *.css -x "test/*" "*/.*" ".*"
echo "packed $(cd ../../dist && pwd)/govault-firefox-${version}.zip"
