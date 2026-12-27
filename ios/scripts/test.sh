#!/bin/sh
# Everything that can be tested on a Mac without an iPhone: DexaFixKit and the app in a simulator.
set -eu
cd "$(dirname "$0")/.."
scripts/test-kit.sh
scripts/build.sh test
