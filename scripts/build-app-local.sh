#!/bin/sh
# Builds the macOS app for this Mac and signs it with a self-created
# code-signing certificate, so the login Keychain keeps trusting rebuilds.
#
#   scripts/build-app-local.sh [certificate name]
#
# An ad-hoc signature changes with every build, and macOS then asks for
# the login password once for every Keychain item the app reads. A
# certificate signature keeps the app's identity, so after one "Always
# Allow" per item the prompts stop. Without the certificate the app stays
# ad-hoc signed. It also adds the Firefox helper govault-nm to the bundle.
set -eu

root="$(cd "$(dirname "$0")/.." && pwd)"
cert="${1:-GoVault Local Signing}"
cd "$root"

target=macos_amd64
if [ "$(sysctl -n hw.optional.arm64 2>/dev/null || echo 0)" = 1 ]; then
	target=macos_arm64
fi
# -channel none: no official updates for this copy, which would replace it
# without its additions; it looks for official releases itself and only
# says that one is out (cmd/govault/officialrelease.go).
CGO_ENABLED=0 scripts/build-release.sh -target "$target" -channel none

version="$(sed -n 's/^version:[[:space:]]*//p' cmd/govault/nsgo.yaml | head -n 1)"
app="dist/GoVault-${version}-${target}/GoVault.app"
[ -d "$app" ] || { echo "build-app-local: $app not found" >&2; exit 1; }

# The Firefox extension's helper rides in the bundle beside gv; Settings
# registers it with Firefox (docs/browser-extension.md).
arch=${target#macos_}
[ "$arch" = arm64 ] || arch=amd64
helper="$app/Contents/MacOS/govault-nm"
CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -o "$helper" ./cmd/govault-nm

if ! security find-identity -p codesigning | grep -q "\"$cert\""; then
	echo "build-app-local: certificate \"$cert\" not found; $app stays ad-hoc signed" >&2
	echo "build-app-local: the Firefox helper then cannot share the app's unlock" >&2
	codesign --force -s - --identifier dev.govault.browser "$helper"
	codesign --force -s - "$app"
	exit 0
fi
# The helper keeps the identifier the app checks before it shares its
# unlock (cmd/govault/browserlink.go).
codesign --force -s "$cert" --identifier dev.govault.browser --options runtime "$helper"
codesign --force -s "$cert" --identifier dev.txchen.govault.gv "$app/Contents/MacOS/gv"
codesign --force -s "$cert" --identifier dev.txchen.govault "$app"
codesign --verify --deep --strict "$app"
echo "signed $app with \"$cert\""
