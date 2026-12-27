#!/usr/bin/env bash
# Runs one of the scripts in ios/scripts on a Mac with Xcode, over SSH: Xcode runs on macOS only.
# ios/README.md says how to set up the Mac.
#
#   remote-mac.sh check                what the Mac has: macOS, Xcode, simulators, Go
#   remote-mac.sh <script> [args]      for example: remote-mac.sh build.sh test
#
# DEXAFIX_MAC           user@host[:port], for example ios-build@host.docker.internal
# DEXAFIX_MAC_KEY       the private key; ~/.ssh/trueforge_devcontainer without it
# DEXAFIX_MAC_DIR       folder in the home of that user; dexafix-ios without it
#
# The checkout is copied as it is, with uncommitted changes and without what git ignores. Build
# output stays on the Mac, so a second run is quicker. Use one folder for each run at the same time.
set -euo pipefail
fail() { echo "remote-mac.sh: $1" >&2; exit 1; }
[ $# -ge 1 ] || fail "usage: $0 check | <script> [args]"
[ -n "${DEXAFIX_MAC:-}" ] || fail "DEXAFIX_MAC is not set: see ios/README.md"

root="$(cd "$(dirname "$0")/../.." && pwd)"
key="${DEXAFIX_MAC_KEY:-$HOME/.ssh/trueforge_devcontainer}"
dir="${DEXAFIX_MAC_DIR:-dexafix-ios}"
[ -r "$key" ] || fail "cannot read the key $key"
[[ "$dir" =~ ^[A-Za-z0-9._-]+$ && "$dir" != . && "$dir" != .. ]] || fail "DEXAFIX_MAC_DIR must be a plain folder name"

target="$DEXAFIX_MAC"
port=22
if [[ "$target" =~ ^(.+):([0-9]+)$ ]]; then
  target="${BASH_REMATCH[1]}"
  port="${BASH_REMATCH[2]}"
fi
[[ "$target" == ?*@?* && "$target" != -* ]] || fail "DEXAFIX_MAC must be user@host[:port]"

# A known_hosts file of its own: the devcontainer mounts the usual one read-only. The first
# connection stores the Mac's key, and a different key is refused after that.
mac() {
  ssh -p "$port" -i "$key" -o IdentitiesOnly=yes -o BatchMode=yes -o ConnectTimeout=10 \
    -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile="$root/ios/.mac_known_hosts" \
    "$target" "$@"
}

# A command over SSH gets no login shell, so Homebrew and Go are not on the PATH by themselves.
# shellcheck disable=SC2016 # expands on the Mac
path='export PATH="$HOME/go/bin:/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin:$PATH" LC_ALL=en_US.UTF-8'

if [ "$1" = check ]; then
  # shellcheck disable=SC2016
  mac "$path"'
    [ "$(uname -s)" = Darwin ] || { echo "this is not a Mac"; exit 1; }
    ok=0
    echo "macOS $(sw_vers -productVersion) $(uname -m)"
    xcodebuild -version || { echo "MISSING: Xcode (see ios/README.md)"; ok=1; }
    xcrun simctl list devices available | grep -m 3 iPhone || { echo "MISSING: an iPhone simulator"; ok=1; }
    go version || echo "no Go: needed only for the bridge core"
    df -h "$HOME" | tail -1
    exit $ok'
  exit
fi

script="$1"
shift
[[ "$script" =~ ^[A-Za-z0-9_-]+\.sh$ && -f "$root/ios/scripts/$script" ]] || fail "no such script: ios/scripts/$script"

# Replace the sources and keep what git ignores (build output, Local.xcconfig): the list of the last
# copy says which files to remove, so a file deleted here goes there too.
cd "$root"
list="$(mktemp)"
trap 'rm -f "$list"' EXIT
git ls-files -z --cached --others --exclude-standard | while IFS= read -r -d '' f; do
  if [ -e "$f" ] || [ -L "$f" ]; then printf '%s\0' "$f"; fi
done > "$list"
echo "Copying $(tr -cd '\0' < "$list" | wc -c) files to $target:$dir" >&2
tar -cz --null -T "$list" | mac "set -e
  mkdir -p $dir
  cd $dir
  if [ -f .remote-files ]; then xargs -0 rm -f -- < .remote-files; fi
  tar -xzf -"
mac "cat > $dir/.remote-files" < "$list"

args=""
for a in "$@"; do args+=" $(printf '%q' "$a")"; done
mac "$path; cd $dir && ios/scripts/$script$args"
