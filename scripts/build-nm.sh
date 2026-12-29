#!/bin/sh
# Builds the browser extension host govault-nm for this Mac and signs it
# with a self-created code-signing certificate, so that the Keychain still
# recognises it after a rebuild. See docs/browser-extension.md.
#
#   scripts/build-nm.sh            build and sign dist/govault-nm
#   scripts/build-nm.sh --install  also register it with Firefox
#
# GOVAULT_SIGN_IDENTITY names the certificate (default: GoVault Local Signing).
set -eu

cd "$(dirname "$0")/.."
identity=${GOVAULT_SIGN_IDENTITY:-GoVault Local Signing}
out=dist/govault-nm

case "$(uname -m)" in
arm64) arch=arm64 ;;
x86_64)
	# An x86_64 shell on Apple silicon runs under Rosetta; build for the chip.
	if [ "$(sysctl -n hw.optional.arm64 2>/dev/null || echo 0)" = 1 ]; then arch=arm64; else arch=amd64; fi
	;;
*) echo "build-nm: unsupported machine $(uname -m)" >&2; exit 1 ;;
esac

mkdir -p dist
CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -o "$out" ./cmd/govault-nm
echo "built $out ($arch)"

if security find-identity -p codesigning | grep -q "\"$identity\""; then
	# A fixed identifier keeps the designated requirement, and with it the
	# Keychain's access list, the same from one build to the next.
	codesign --force --sign "$identity" --identifier dev.govault.browser --options runtime "$out"
	echo "signed with \"$identity\""
else
	echo "build-nm: no code-signing certificate \"$identity\"; the build keeps its ad-hoc signature." >&2
	echo "build-nm: the Keychain will then ask again after every rebuild (see docs/browser-extension.md)." >&2
fi

if [ "${1:-}" = --install ]; then
	"$out" install-firefox
fi
