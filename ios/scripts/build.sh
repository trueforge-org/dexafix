#!/bin/sh
# Builds the app for the simulator, unsigned, on a Mac with Xcode 16 or later. With "test" it also
# runs the app's unit tests.
#
#   build.sh [test]
#
# DEXAFIX_SIMULATOR names the simulator; without it the first available iPhone is taken.
set -eu
fail() { echo "build.sh: $1" >&2; exit 1; }
case "${1:-}" in "") action=build ;; test) action=test ;; *) fail "usage: $0 [test]" ;; esac
[ "$(uname -s)" = Darwin ] || fail "this needs macOS"
xcodebuild -version > /dev/null 2>&1 || fail "Xcode is missing: install it and run sudo xcode-select -s /Applications/Xcode.app"
cd "$(dirname "$0")/.."
[ -d BridgeCore.xcframework ] || scripts/build-core.sh
if [ -n "${DEXAFIX_SIMULATOR:-}" ]; then
  destination="platform=iOS Simulator,name=$DEXAFIX_SIMULATOR"
else
  id="$(xcrun simctl list devices available | sed -n 's/^ *iPhone.*(\([0-9A-F-]\{36\}\)).*/\1/p' | head -n 1)"
  [ -n "$id" ] || fail "no iPhone simulator: add one in Xcode, Settings, Components"
  destination="platform=iOS Simulator,id=$id"
fi
xcodebuild "$action" -project DexaFix.xcodeproj -scheme DexaFix -destination "$destination" \
  -derivedDataPath build CODE_SIGNING_ALLOWED=NO
