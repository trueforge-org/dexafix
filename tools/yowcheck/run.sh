#!/usr/bin/env bash
# Test DexaFix with YourOwnWeigh's (YOW) own tools. YOW is third-party code: it is checked out into a
# temporary folder and run only inside a new container that gets no mounts, no variables of this
# shell and, while it runs, no network. It needs Docker, git, curl, Go and Python 3.
#
#   tools/yowcheck/run.sh
#
# With YOWCHECK_OUT=DIR the logs, the records of the simulated scales and what each walk observed are
# copied to DIR at the end (they hold the keys of this throwaway installation).
#
# The job "yow" of .github/workflows/ci.yaml runs it. driver.py, check_scale_api.py and
# compare_firmware.py say what they do.
set -euo pipefail

YOW_REPOSITORY=https://github.com/tomanthony/YourOwnWeigh
IMAGE=python:3.13-slim@sha256:608ead88b4be5e5f73e861b3fc7cc07076c9565a907051140a252e4d7be36534

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
# The workflow names the commit; without it, it is read from pkg/yow/upstream/UPSTREAM.md.
YOW_COMMIT=${YOW_COMMIT:-$(sed -n 's/^- \*\*Pinned commit:\*\* `\([a-f0-9]\{40\}\)`.*/\1/p' "$root/pkg/yow/upstream/UPSTREAM.md")}
[[ "$YOW_COMMIT" =~ ^[a-f0-9]{40}$ ]]
work=$(mktemp -d)
container="dexafix-yowcheck-$$"
cleanup() {
  # What each walk observed, to look into a failure.
  if [ -n "${YOWCHECK_OUT:-}" ]; then docker cp "$container:/tmp/yowcheck" "$YOWCHECK_OUT" || true; fi
  docker rm --force --volumes "$container" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

echo "--- check out YOW at $YOW_COMMIT"
git init --quiet "$work/yow"
git -C "$work/yow" fetch --quiet --depth 1 "$YOW_REPOSITORY" "$YOW_COMMIT"
git -C "$work/yow" checkout --quiet --detach FETCH_HEAD
test "$(git -C "$work/yow" rev-parse HEAD)" = "$YOW_COMMIT"

# The server patches Withings' stock firmware, which it would download, and so do the comparisons
# with YOW's patcher. The images are fetched here instead, so that the container needs no network;
# the addresses and the hashes are those of YOW's recipes. They are never committed.
echo "--- fetch the stock firmware of every recipe"
recipes=("$work/yow/bridge/src/yow_bridge/firmware/recipes/"*.json)
test "${#recipes[@]}" -eq 7
mkdir "$work/stock"
for recipe in "${recipes[@]}"; do
  read -r url sum < <(python3 -I -c 'import json,sys; r=json.load(open(sys.argv[1])); print(r["url"], r["sourceSha256"])' "$recipe")
  [[ "$sum" =~ ^[a-f0-9]{64}$ ]]
  [[ "$url" =~ ^https?://cdnfw\.withings\.net/ ]]
  curl --fail --silent --show-error --retry 3 --max-time 120 --max-filesize 4000000 --output "$work/stock/$sum.bin" "$url"
  echo "$sum  $work/stock/$sum.bin" | sha256sum --check --quiet
done
# The Sleep mat (WSM02) recipes use the same stock image of 6201, whose address is not in the
# OpenThings recipe file. It is the pinned stock image of pkg/yow/profile/sleep.go.
sleep_url=https://cdnfw.withings.net/wsm02/wsm02_6201_ecJHuz.bin
sleep_sum=d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3
curl --fail --silent --show-error --retry 3 --max-time 120 --max-filesize 4000000 --output "$work/stock/$sleep_sum.bin" "$sleep_url"
echo "$sleep_sum  $work/stock/$sleep_sum.bin" | sha256sum --check --quiet
# The WBS08 (Body Scan) recipe of DexaFix (pkg/recipes/WBS08/3201/df1.json) takes Withings' stock image
# 3201, which YourOwnWeigh's recipes do not list. The file name and the hash are those of
# docs/research/firmware-analysis/wbs08/firmware-offer.md. The offer named the host wbs08-fw, whose
# certificate does not verify; cdnfw serves the same file.
wbs08_url=https://cdnfw.withings.net/wbs08/wbs08_3201_xtPZbO.bin
wbs08_sum=35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784
curl --fail --silent --show-error --retry 3 --max-time 120 --max-filesize 4000000 --output "$work/stock/$wbs08_sum.bin" "$wbs08_url"
echo "$wbs08_sum  $work/stock/$wbs08_sum.bin" | sha256sum --check --quiet

echo "--- patch and check the real images with DexaFix"
(cd "$root" && DEXAFIX_TEST_FIRMWARE_DIR="$work/stock" go test -count=1 -run RealStockImages ./pkg/yow/patch)

echo "--- build DexaFix"
arch=$(docker version --format '{{.Server.Arch}}')
(cd "$root" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o "$work/dexafix" . &&
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o "$work/yowfirmware" ./tools/yowfirmware &&
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o "$work/yowsim" ./tools/yowsim &&
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o "$work/yowbridge" ./tools/yowbridge)

echo "--- make the container"
docker run --detach --name "$container" --cap-drop ALL --security-opt no-new-privileges "$IMAGE" sleep 4800 >/dev/null
docker cp "$here/requirements.txt" "$container:/requirements.txt"
docker exec "$container" pip install --quiet --no-cache-dir --disable-pip-version-check --root-user-action ignore \
  --require-hashes --no-deps --only-binary :all: --requirement /requirements.txt
docker network disconnect bridge "$container"
mkdir "$work/driver"
cp "$here/driver.py" "$here/check_scale_api.py" "$here/compare_firmware.py" "$work/driver/"
chmod -R a+rX "$work"
docker cp "$work/dexafix" "$container:/dexafix"
docker cp "$work/yowfirmware" "$container:/yowfirmware"
docker cp "$work/yowsim" "$container:/yowsim"
docker cp "$work/yowbridge" "$container:/yowbridge"
docker cp "$work/driver" "$container:/driver"
docker cp "$work/yow" "$container:/yow"
docker cp "$work/stock" "$container:/stock"

# As nobody: port 80, which a scale uses, needs no rights in a container.
docker exec --user 65534:65534 "$container" timeout 2400 python3 -I -B /driver/driver.py \
  --dexafix /dexafix --yowsim /yowsim --yowbridge /yowbridge --yow /yow --stock /stock

echo "--- compare DexaFix's firmware patcher with YOW's"
docker exec --user 65534:65534 "$container" timeout 900 python3 -I -B /driver/compare_firmware.py \
  --tool /yowfirmware --yow /yow --stock /stock
