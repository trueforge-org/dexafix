#!/usr/bin/env bash
# Builds and tests DexaFixKit in the official Swift container, for a machine with Docker and without
# Swift, such as the devcontainer.
#
#   test-kit-docker.sh
#
# The package goes in through a pipe and not as a mount, because the Docker daemon may run on another
# host that does not see this checkout. The build is kept in the volume dexafix-swift-build, so that a
# second run is quick; remove it with: docker volume rm dexafix-swift-build
#
# DEXAFIX_SWIFT_IMAGE names another image.
set -euo pipefail
image="${DEXAFIX_SWIFT_IMAGE:-swift:6.4.4}"
cd "$(dirname "$0")/.."
command -v docker > /dev/null || { echo "test-kit-docker.sh: docker is missing" >&2; exit 1; }
paths=(DexaFixKit scripts/test-kit.sh)
# Example answers of the server that the tests read.
if [ -d fixtures ]; then paths+=(fixtures); fi
tar -c --exclude=.build --exclude=.swiftpm "${paths[@]}" |
  docker run --rm -i -v dexafix-swift-build:/build "$image" bash -c '
    set -e
    mkdir -p /src/ios/DexaFixKit
    ln -s /build /src/ios/DexaFixKit/.build
    tar -x -C /src/ios
    /src/ios/scripts/test-kit.sh'
