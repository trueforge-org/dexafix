#!/bin/sh
# Everything that can be tested on a Mac without an iPhone: the Go bridge core, DexaFixKit and the app
# in a simulator.
set -eu
cd "$(dirname "$0")/.."
(cd core && go vet ./... && go test -count=1 ./...)
scripts/test-kit.sh
scripts/build.sh test
