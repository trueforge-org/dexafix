# Firmware recipes

One file per patched firmware image: `<model>/<stock version>/<id>.json`, for example
`WBS06/1181/yow127.json`. The model is YOW's key (`WBS03`, not `WS30`), or our name for a sleep mat
(`WSM02`). Recipes change by pull request only.

A recipe is a defined change from stock firmware to an image. Who wrote it is its provenance: YOW's
recipes, OpenThings' recipes for the Sleep mat, and DexaFix's recipes are all recipes. A recipe
that starts from the stock image is a **complete recipe**; one written as changes on the stock
image or on another recipe of the folder is a **derived recipe**.

| File | Format | What it is |
| --- | --- | --- |
| `yow<version>.json` | `YOW-recipe-v1` | **YOW's (MIT), copied unchanged.** Do not edit by hand: `tools/yowsync` takes them over. The number is the recipe's `version`. |
| `ot<version>.json` | `YOW-recipe-v1` | **OpenThings' (MIT) for the Sleep mat, copied unchanged** from the commit in `pkg/yow/upstream/openthings/SOURCE.md`. To add a build, copy its recipe here and add its line to `pkg/yow/profile/sleep.go`. |
| `<id>.json` | `DexaFix-recipe-v2` | A DexaFix recipe, complete or derived. This is the format tools write. |
| `<id>.json` | `DexaFix-image-v1` | An older complete DexaFix recipe, still read; its meaning is unchanged. |
| `<id>.json` | `DexaFix-recipe-v1` | An older derived DexaFix recipe, still read; its meaning is unchanged. |

A complete `DexaFix-recipe-v2` recipe has the fields of YOW's format plus `id`, `label` and
`description`, and no `base`. A derived recipe has `format`, `id`, `label`, `description` (may be
empty), `model`, `base`, `writes`, `outputSize` and `outputSha256`: `base` is `stock` or the id of
a complete recipe of the same folder (`"base": "yow127"`). The two forms share one format and one
protocol version.

The `id` is the file name: lower case letters, digits and `-`, never `stock`, or `yow` or `ot` and a number.
All complete recipes of a folder start from the same stock image, and a folder with a derived recipe has at
least one complete recipe. The default of a model is the recipe whose output is pinned in
`pkg/yow/profile/firmware.go`, or the target build in `pkg/yow/profile/sleep.go`.

## Adding a derived recipe

Write the file in the canonical format with `format` (`DexaFix-recipe-v2`), `id`, `label`,
`description`, `model`, `base` and `writes` (offset, length and bytes; leave the hashes and the
output size out), then fill them in and write the canonical format:

    go run ./tools/yowfirmware seal pkg/recipes/<model>/<stock version>/<id>.json --stock-dir <dir>

`<dir>` holds the stock images as `<sha256>.bin`. An existing `DexaFix-recipe-v1` draft can be
sealed the same way; `seal` writes `DexaFix-recipe-v2`. A derived recipe may only change bytes of
the application section, never a version word or a checksum.

## Adding a complete recipe

A complete recipe is written with all its hashes; `seal` does not make them. Its stock image must be
one that `pkg/withings/model` knows and that the profile in `pkg/yow/profile` can update from, and
its `version` one the profile accepts from an owner.

## Checking

    go run ./tools/yowfirmware check --stock-dir <dir>
    go test ./pkg/yow/recipe
