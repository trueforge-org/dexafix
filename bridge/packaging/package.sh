#!/usr/bin/env bash
# Builds the bridge program and packs it for one system, as release.yaml does.
#
#   package.sh <linux|windows|darwin> <amd64|arm64|universal> <version> <output folder>
#
# linux:   a tar.gz with a .desktop file. Built natively (cgo), so on a machine of that architecture.
# windows: a zip. No cgo, so it builds on any system.
# darwin:  "universal" only: a zip of an ad-hoc signed .app. Needs macOS (cgo, lipo, codesign).
#
# Every archive carries LICENSE, THIRD_PARTY_NOTICES and the licences of what is linked in.
set -euo pipefail

if [ "$#" -ne 4 ]; then
  echo "usage: $0 <linux|windows|darwin> <amd64|arm64|universal> <version> <output folder>" >&2
  exit 2
fi
os="$1" arch="$2" version="$3"
if ! [[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$ ]]; then
  echo "not a version like v1.2.3: $version" >&2
  exit 2
fi
mkdir -p "$4"
out="$(cd "$4" && pwd)"
here="$(cd "$(dirname "$0")" && pwd)"
cd "$here/.." # the bridge module
root="$(cd .. && pwd)"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
stage="$work/stage"
mkdir "$stage"
name="dexafix-bridge_${version#v}_${os}_${arch}"
ldflags="-X main.version=$version"

# notices <folder> puts the licence files in it.
notices() {
  cp "$root/LICENSE" "$root/THIRD_PARTY_NOTICES" "$1/"
}

case "$os/$arch" in
  linux/amd64 | linux/arm64)
    CGO_ENABLED=1 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "$ldflags" -o "$stage/dexafix-bridge" .
    cp "$here/dexafix-bridge.desktop" "$stage/"
    notices "$stage"
    CGO_ENABLED=1 "$here/licenses.sh" "$stage/THIRD_PARTY_LIBRARIES" "linux/$arch"
    tar -C "$stage" -czf "$out/$name.tar.gz" .
    ;;
  windows/amd64 | windows/arm64)
    CGO_ENABLED=0 GOOS=windows GOARCH="$arch" go build -trimpath -ldflags "-H windowsgui $ldflags" -o "$stage/dexafix-bridge.exe" .
    notices "$stage"
    CGO_ENABLED=0 "$here/licenses.sh" "$stage/THIRD_PARTY_LIBRARIES" "windows/$arch"
    (cd "$stage" && zip -q -X -r "$out/$name.zip" .)
    ;;
  darwin/universal)
    export MACOSX_DEPLOYMENT_TARGET=13.0 # the oldest macOS that this Go version runs on
    for a in arm64 amd64; do
      CGO_ENABLED=1 GOOS=darwin GOARCH="$a" go build -trimpath -ldflags "$ldflags" -o "$work/dexafix-bridge-$a" .
    done
    app="$stage/DexaFix Bridge.app"
    mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
    lipo -create -output "$app/Contents/MacOS/dexafix-bridge" "$work/dexafix-bridge-arm64" "$work/dexafix-bridge-amd64"
    # CFBundle versions are numbers only.
    short="${version#v}"
    short="${short%%[-+]*}"
    sed "s/@VERSION@/$short/g" "$here/Info.plist" > "$app/Contents/Info.plist"
    plutil -lint "$app/Contents/Info.plist"
    # Beside the .app for who opens the zip, and inside it so that they travel with the program.
    notices "$stage"
    CGO_ENABLED=1 "$here/licenses.sh" "$stage/THIRD_PARTY_LIBRARIES" darwin/arm64 darwin/amd64
    cp "$stage/LICENSE" "$stage/THIRD_PARTY_NOTICES" "$stage/THIRD_PARTY_LIBRARIES" "$app/Contents/Resources/"
    # Ad-hoc signature (no certificate). Last, because it seals what is in the .app.
    codesign --force --sign - "$app"
    codesign --verify --strict "$app"
    ditto -c -k --norsrc "$stage" "$out/$name.zip"
    ;;
  *)
    echo "no such package: $os/$arch" >&2
    exit 2
    ;;
esac
echo "$out/$name"
