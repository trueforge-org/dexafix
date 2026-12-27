#!/bin/sh
# Builds the macOS universal (Apple silicon and Intel) bridge program on a Mac, with the same
# package.sh as release.yaml, and checks the archive.
#
#   build-macos.sh [version] [output folder]
#
# version:       like v1.2.3; without it, what git says of the checkout.
# output folder: without it, bridge-dist/ in the repository.
#
# Needs macOS, Go and the Xcode command line tools. The .app gets an ad-hoc signature only.
set -eu

fail() {
  echo "build-macos.sh: $1" >&2
  exit 1
}

usage="usage: $0 [version] [output folder]"
case "${1:-}" in
  -h | --help)
    echo "$usage"
    exit 0
    ;;
esac
if [ "$#" -gt 2 ]; then
  echo "$usage" >&2
  exit 2
fi

[ "$(uname -s)" = Darwin ] || fail "this needs macOS: cgo, lipo and codesign with Apple's SDK"
# Before git: without these tools, git on a Mac is only a stub.
xcrun --find clang > /dev/null 2>&1 || fail "the Xcode command line tools are missing: run xcode-select --install"
command -v go > /dev/null || fail "Go is missing: install it from https://go.dev/dl/ or with brew install go"

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"

version="${1:-}"
if [ -z "$version" ]; then
  # A checkout without tags, or a source archive without git, has no version.
  version="$(git -C "$root" describe --tags --match 'v[0-9]*' --dirty)" || version="v0.0.0-snapshot"
fi
out="${2:-$root/bridge-dist}"

echo "Building dexafix-bridge $version for macOS (arm64 and amd64)"
"$here/package.sh" darwin universal "$version" "$out"

zip="$(cd "$out" && pwd)/dexafix-bridge_${version#v}_darwin_universal.zip"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
ditto -x -k "$zip" "$work"
app="$work/DexaFix Bridge.app"
archs="$(lipo -archs "$app/Contents/MacOS/dexafix-bridge")"
for arch in arm64 x86_64; do
  case " $archs " in
    *" $arch "*) ;;
    *) fail "the program is not universal, it has only $archs: $zip" ;;
  esac
done
codesign --verify --strict "$app" || fail "the signature does not verify: $zip"
echo "Done: $zip"
