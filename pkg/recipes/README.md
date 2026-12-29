# Firmware recipes

One file per patched firmware image: `<model>/<stock version>/<id>.json`, for example
`WBS06/1181/yow127.json`. The model is YOW's key (`WBS03`, not `WS30`), or our name for a sleep mat
(`WSM02`). Recipes change by pull request only.

| File | Format | What it is |
| --- | --- | --- |
| `yow<version>.json` | `YOW-recipe-v1` | **YOW's (MIT), copied unchanged.** Do not edit by hand: `tools/yowsync` takes them over. The number is the recipe's `version`. |
| `ot<version>.json` | `YOW-recipe-v1` | **OpenThings' (MIT) for the Sleep mat, copied unchanged** from the commit in `pkg/yow/upstream/openthings/SOURCE.md`. To add a build, copy its recipe here and add its line to `pkg/yow/profile/sleep.go`. |
| `<id>.json` | `DexaFix-image-v1` | A complete recipe of ours: stock image to patched image. The fields of YOW's format plus `id`, `label` and `description`. |
| `<id>.json` | `DexaFix-recipe-v1` | An add-on: a few writes on top of a complete recipe of the same folder (`"base": "yow127"`) or of the stock image (`"base": "stock"`). |

The `id` is the file name: lower case letters, digits and `-`, never `stock`, or `yow` or `ot` and a number.
All complete recipes of a folder start from the same stock image, and a folder with an add-on has at
least one. The default of a model is the recipe whose output is pinned in
`pkg/yow/profile/firmware.go`, or the target build in `pkg/yow/profile/sleep.go`.

## Adding an add-on

Write the file with `format`, `id`, `label`, `description`, `model`, `base` and `writes` (offset,
length and bytes; leave the hashes and the output size out), then fill them in:

    go run ./tools/yowfirmware seal pkg/recipes/<model>/<stock version>/<id>.json --stock-dir <dir>

`<dir>` holds the stock images as `<sha256>.bin`. A recipe may only change bytes of the application
section, never a version word or a checksum.

## Adding a complete recipe

A complete recipe is written with all its hashes; `seal` does not make them. Its stock image must be
one that `pkg/withings/model` knows and that the profile in `pkg/yow/profile` can update from, and
its `version` one the profile accepts from an owner.

## Checking

    go run ./tools/yowfirmware check --stock-dir <dir>
    go test ./pkg/yow/recipe
