#!/usr/bin/env bash
# Writes the licences of everything that is linked into the bridge program for the given systems, from
# the module cache, so the list cannot lag behind go.mod. CGO_ENABLED must be that of the build.
#
#   licenses.sh <output file> <os/arch>...
#
# Fails when a linked module has no licence file.
set -euo pipefail

out="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
shift
cd "$(dirname "$0")/.." # the bridge module

list="$(mktemp)"
files="$(mktemp)"
trap 'rm -f "$list" "$files"' EXIT

# One line per linked package of another module: module|version|module folder|package folder|package.
# The two DexaFix modules are left out: LICENSE and THIRD_PARTY_NOTICES cover them.
for target in "$@"; do
  GOOS="${target%/*}" GOARCH="${target#*/}" go list -deps \
    -f '{{if not .Standard}}{{with .Module}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}|{{.Dir}}|{{.ImportPath}}{{end}}' . >> "$list"
done
sort -u -o "$list" "$list"

modules=""
while IFS='|' read -r module version moddir pkgdir pkg; do
  case "$module" in github.com/trueforge-org/dexafix | github.com/trueforge-org/dexafix/bridge) continue ;; esac
  modules="$modules$module"$'\n'
  # The package's folder and those above it, up to the module's: some parts have a licence of their own.
  dir="$pkgdir"
  while :; do
    find "$dir" -maxdepth 1 -type f \( -iname 'LICEN[CS]E*' -o -iname 'COPYING*' -o -iname 'NOTICE*' -o -iname 'PATENTS*' -o -iname 'UNLICENSE*' \) |
      while read -r f; do echo "$module|$version|${f#"$moddir"/}|$f"; done >> "$files"
    [ "$dir" != "$moddir" ] || break
    dir="$(dirname "$dir")"
  done
  # The Go fonts, which the window draws with, have their licence in a README beside the font files.
  case "$pkg" in
    golang.org/x/image/font/gofont/*) echo "$module|$version|font/gofont/ttfs/README|$moddir/font/gofont/ttfs/README" >> "$files" ;;
  esac
done < "$list"
sort -u -o "$files" "$files"

for module in $(printf '%s' "$modules" | sort -u); do
  grep -q "^$module|" "$files" || { echo "no licence file for $module" >&2; exit 1; }
done

goroot="$(go env GOROOT)"
[ -f "$goroot/LICENSE" ] || { echo "no LICENSE in $goroot" >&2; exit 1; }

entry() { # title, file
  printf '\n================================================================================\n%s\n================================================================================\n\n' "$1"
  cat "$2"
}

{
  echo "Licences of the libraries linked into dexafix-bridge"
  entry "Go standard library and runtime, $(go env GOVERSION): LICENSE" "$goroot/LICENSE"
  if [ -f "$goroot/PATENTS" ]; then
    entry "Go standard library and runtime: PATENTS" "$goroot/PATENTS"
  fi
  while IFS='|' read -r module version rel file; do
    entry "$module $version: $rel" "$file"
  done < "$files"
} > "$out"
