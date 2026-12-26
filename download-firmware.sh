#!/usr/bin/env bash
# Download the known Withings STOCK firmware images into firmware-files/ and
# verify each against its pinned size and SHA-256.
#
# The download URLs, sizes and hashes are read straight from the source of truth
# in the Go code, so this script never drifts from the pins:
#   - pkg/yow/profile/firmware.go   (the recipe-pinned stock image of each model)
#   - pkg/withings/model/firmware.go (otherFirmware: known images no recipe pins)
# Together these are what model.KnownFirmware() returns, which now covers more
# Withings Wi-Fi devices than scales (Thermo, Sleep, the Aura mat and dock, the
# Home camera); see docs/developer/33-firmware-download-sources.md for every
# address and its source, and for the devices whose address is not yet known. A
# few images have no published hash; they are downloaded but marked "not verified".
#
# Only stock images are downloadable: the patched YOW images are built locally
# (the yow-patch worker / tools/yowfirmware), not served by Withings.
#
# Usage: ./download-firmware.sh [DIR]   (DIR defaults to ./firmware-files)
# Re-running skips files already present with the correct hash.

set -euo pipefail

cd "$(dirname "$0")"
DIR="${1:-firmware-files}"
mkdir -p "$DIR"

ok=0; unver=0; fail=0

fetch() { # model version size sha url
  local model="$1" version="$2" size="$3" sha="$4" url="$5" out got_size got_sha
  out="$DIR/$(echo "$model" | tr '[:upper:]' '[:lower:]')_${version}_stock.bin"

  if [ -f "$out" ]; then
    if [ -n "$sha" ]; then
      [ "$(sha256sum "$out" | cut -d' ' -f1)" = "$sha" ] && {
        echo "ok (cached)   $model $version  $out"; ok=$((ok + 1)); return; }
    else
      echo "exists (unverified, no pinned hash)  $model $version  $out"
      unver=$((unver + 1)); return
    fi
  fi

  echo "downloading   $model $version  <- $url"
  if ! curl -fsS -o "$out" "$url"; then
    echo "FAILED        $model $version  (download error)" >&2
    fail=$((fail + 1)); return
  fi

  if [ -z "$sha" ]; then
    echo "downloaded    $model $version  $out  (no pinned hash, not verified)"
    unver=$((unver + 1)); return
  fi
  got_size=$(stat -c%s "$out"); got_sha=$(sha256sum "$out" | cut -d' ' -f1)
  if { [ -n "$size" ] && [ "$got_size" != "$size" ]; } || [ "$got_sha" != "$sha" ]; then
    echo "FAILED        $model $version  (size $got_size want ${size:-?}; sha got $got_sha)" >&2
    fail=$((fail + 1)); return
  fi
  echo "verified      $model $version  $out"
  ok=$((ok + 1))
}

# Normalised records "model<TAB>version<TAB>size<TAB>sha<TAB>url" from both files.
records() {
  # pkg/yow/profile/firmware.go: a Model/StockURL line, then the Stock Image line.
  awk '
    /Model:[[:space:]]*"[^"]+",[[:space:]]*StockURL:/ {
      m=$0; sub(/.*Model:[[:space:]]*"/,"",m); sub(/".*/,"",m)
      u=$0; sub(/.*StockURL:[[:space:]]*"/,"",u); sub(/".*/,"",u)
      have=1; next
    }
    have && /Stock:[[:space:]]*Image\{/ {
      v=$0; sub(/.*Version:[[:space:]]*/,"",v); sub(/[^0-9].*/,"",v)
      s=$0; sub(/.*Size:[[:space:]]*/,"",s); sub(/[^0-9].*/,"",s)
      h=""; if ($0 ~ /SHA256:/){ h=$0; sub(/.*SHA256:[[:space:]]*"/,"",h); sub(/".*/,"",h) }
      printf "%s\t%s\t%s\t%s\t%s\n", m, v, s, h, u; have=0
    }
  ' pkg/yow/profile/firmware.go

  # pkg/withings/model/firmware.go: the otherFirmware block; one record per {...}.
  awk '
    /var otherFirmware/ { inblk=1 }
    inblk && /\{/ { dev=""; ver=""; url=""; size=""; sha="" }
    inblk {
      if ($0 ~ /Device:/)  { t=$0; sub(/.*Device:[[:space:]]*"/,"",t);  sub(/".*/,"",t);        dev=t }
      if ($0 ~ /Version:/) { t=$0; sub(/.*Version:[[:space:]]*/,"",t);  sub(/[^0-9].*/,"",t);    ver=t }
      if ($0 ~ /URL:/)     { t=$0; sub(/.*URL:[[:space:]]*"/,"",t);     sub(/".*/,"",t);         url=t }
      if ($0 ~ /Size:/)    { t=$0; sub(/.*Size:[[:space:]]*/,"",t);     sub(/[^0-9].*/,"",t);    size=t }
      if ($0 ~ /SHA256:/)  { t=$0; sub(/.*SHA256:[[:space:]]*"/,"",t);  sub(/".*/,"",t);         sha=t }
    }
    inblk && /\}/ {
      if (dev != "" && url != "") { printf "%s\t%s\t%s\t%s\t%s\n", dev, ver, size, sha, url; dev=""; url="" }
    }
    /^\}/ { inblk=0 }
  ' pkg/withings/model/firmware.go
}

while IFS=$'\t' read -r model version size sha url; do
  [ -z "${model:-}" ] && continue
  fetch "$model" "$version" "$size" "$sha" "$url"
done < <(records)

echo
echo "verified $ok, unverified (no pinned hash) $unver, failed $fail, in $DIR/"
[ "$fail" -eq 0 ]
