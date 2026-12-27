#!/usr/bin/env bash
# Builds and tests the DexaFixKit Swift package. Runs on Linux and macOS with Swift 6.
set -euo pipefail
package="$(cd "$(dirname "$0")/../DexaFixKit" && pwd)"
swift build --package-path "$package"
swift test --package-path "$package"
