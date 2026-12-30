# Plan: patching stored firmware on the server {#yow-server-patching-plan}

This page is the plan and the working instructions for adding server-side firmware patching to the
Admin section. It is kept up to date on the branch `feat/yow-firmware-patch`, so that the work can be
carried on from the repository alone.

## Status {#yow-patching-status}

**Implemented.** The server patches and checks stored firmware, and since 2026-12-28 (design goal 18)
its own bridge always gets the image from the server; the store has no off switch any more. The rest of this page is the plan as it
was agreed; [the differences](#yow-patching-differences) are listed below. How it works is in
[design section 24.7](12-yow-design.md#247-firmware-store), how to use it in the
[admin guide](../admin/12-yow-scales.md#yow-firmware-patch).

### Current behaviour note {#yow-patching-current}

Since commit `bad7d7dd` ("feat: choose a firmware recipe per model and stock version") a model may have
several recipes, each starting from one stock image, and each stock version folder can hold YOW's
`yow<version>.json` next to DexaFix recipes, complete or derived. A recipe names itself `<stock version>/<id>`; an
empty id is the model's default (the pinned release). What this page calls "the recipe of a model" is
therefore that default; **patch** and **verify** act on one named recipe, and **Patch all** builds every
missing output of every stored pinned stock image. The historical prose below is kept as it was agreed;
where it says "the recipe" it means the default of a model, and where it describes one recipe per model
it now means one default plus any number of alternatives.

| Step | Contents | State |
| --- | --- | --- |
| 1 | reuse page | implemented |
| 2 | recipes and sync tool | implemented |
| 3 | `recipe` and `patch` packages, `tools/yowfirmware` | implemented |
| 4 | real-image test and CI comparison | implemented |
| 5 | `yow-patch` worker, secrets, Compose | implemented |
| 6 | store and backend | implemented |
| 7 | API client and pages | implemented |
| 8 | remaining docs, code and security review | docs written; the final test run and the reviews are open |

Nothing here was tried on a real scale.

### Where the result differs from the plan {#yow-patching-differences}

- A check that fails is a failed job that names the check, not a successful job with a refused result.
- The page takes each image's latest check from the job history (the latest 200 patch jobs); nothing
  is stored with the image.
- Patching a stock image when it arrives has no cap of its own. A set-up asks at most once an hour and
  4 times a day per model.
- A damaged stored stock image makes the job fail and is not deleted by itself.
- **Verify**, like patching, asks for the second-factor step-up only.
- The binary embeds YOW's recipes, so it now holds their replacement bytes
  ([licence](25-yow-reuse.md#yow-reuse-licence)).

## The request {#yow-patching-request}

As given by the maintainer, in their words or closely:

- "Based on the admin interface to manually download firmwares, also add an admin feature to modify
  downloaded firmwares (or all)."
- The modification tooling is based on the framework by YOW; reuse their JSON files and firmware
  specifications where that makes future improvements easier to maintain.
- Include tooling to test and verify the firmware modifications. Preferably not their Python, as this
  is a Go project.
- Make the plan detailed, with references to our docs and to YOW's docs and files.
- Investigate whether YOW's code should do the patching in a separate worker. Chosen: a Go port in its
  own worker.
- Document thoroughly which parts of YOW are used and which are not.
- Open a draft pull request right away and append changes to it.
- Do not wait for tests: start the next stage while they run, or test at the end.
- Write the plan and the instructions into `docs/`.

## Asked along the way {#yow-patching-added}

- Update the ContainerForge image, its Dockerfile and the Compose file. The image change is
  [containerforge PR 7040](https://github.com/trueforge-org/containerforge/pull/7040). Here, the
  default image tag of the Compose file and the examples is now `rolling`, because no `latest` tag
  exists. The Compose file of this branch needs the next DexaFix release as well as that image.

## 0. Context

**Today.** Admin → Firmware can fetch stock images through the `yow-firmware` worker and keep them in `yow_firmware`. It cannot modify them. A patched image exists on the server only after a user's Python bridge built one and the server read it back ([design 24.7](12-yow-design.md#247-firmware-store), [admin guide](../admin/12-yow-scales.md#yow-firmware-store)).

**Wanted.** An administrator patches stored images on the server, one or all. The tooling follows YOW's framework, reuses its JSON recipes so that upstream improvements arrive by a sync, is written in Go, and can prove its output right.

### Decisions taken with the user

| Question | Answer |
| --- | --- |
| Which modifications? | YOW's recipes **and our own** recipes. No free-form editing of arbitrary images |
| Verification | Go checks, real stock images, **and a comparison with YOW's Python code, in CI only** |
| When to patch | **Buttons and automatically** |
| Where does it run? | **A Go port, in its own worker** (`yow-patch`) |

### What this overturns

"The server does not patch images itself" ([design, Current goals](12-yow-design.md#current-goals-2026-12-23), [24.1](12-yow-design.md#241-decisions)). The [bridge-alternatives plan](16-bridge-alternatives-plan.md#server-side-go-patcher) already proposes a Go patcher, run inside the api. This plan builds it, runs it in a worker instead, and adds DexaFix recipes.

**Unchanged.** The api makes no outgoing connection, the Python bridge needs no change, no database migration (`origin` is free text).

### Placement: what was compared

| | Go in the api | **Go in a worker (chosen)** | YOW's Python in a worker |
| --- | --- | --- | --- |
| Parses image bytes in the process with the keys | yes | **no** | no |
| New deployment parts | none | secret, container | secret, container, Python image |
| Automatic patch during a set-up | immediate | queued, the set-up does not wait | queued |
| New YOW container format | by hand | by hand (CI shows the gap) | arrives with the sync |
| Third-party code in production | no | no | yes |

In every variant the api accepts an output only with the expected SHA-256, so a faulty patcher cannot get a different image stored.

## 1. References

### Our docs

| Page | Used for |
| --- | --- |
| [How YOW patches firmware](22-yow-firmware-patching.md) | shape of a patch (§1–2), container families (§3), recipe pipeline (§5), per-model table (§6) |
| [Finding what to patch](23-yow-firmware-discovery.md) | container layouts (§3.1–3.3), **what a patch may never touch and every word to keep consistent (§3.4)**, why CRCs are enough (§6), hardware checklist (§9) |
| [Design](12-yow-design.md) | [15.2 threats](12-yow-design.md#152-threats-and-controls), [16 layout and boundaries](12-yow-design.md#161-the-two-trees), [16.5 sync](12-yow-design.md#165-updating-from-yow), [24.3 rights](12-yow-design.md#243-who-may-do-what), [24.7 store](12-yow-design.md#247-firmware-store), [24.9 routes](12-yow-design.md#249-routes-and-pages) |
| [Internals](14-yow-internals.md#yow-firmware-internals) | store, worker modes, the set-up flow through `transfer.go` |
| [Workers](../admin/07-workers.md), [split deployment](../admin/06-split-deployment.md) | how a provider is deployed and secured |
| [OTA firmware plan](20-ota-firmware-plan.md) | the no-signature evidence |
| [`UPSTREAM.md`](../../pkg/yow/upstream/UPSTREAM.md), [`yow.instructions.md`](../../.github/instructions/yow.instructions.md), [`workers.instructions.md`](../../.github/instructions/workers.instructions.md) | attribution (`yow:mirror`), untrusted-source rule, layer and worker rules |

### YOW (MIT), pinned commit `ae2e533867b6`

| File | What it gives us |
| --- | --- |
| [`firmware/__init__.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/__init__.py) | the whole patcher and checker (standard library only): `RELEASES` l.20, `BLOCKED` l.42, `STOCK_PROFILES` l.53, `recipe` l.72, `inspect` l.83, `inspect_wbs13` l.176, `inspect_wbs05s` l.231, `apply` l.309, `generate` l.364 |
| [`firmware/recipes/`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/recipes) | `WBS02/03/04/05/05S/06/13.json`, copied unchanged (about 345 KB) |
| [`application.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/application.py) | `artifact` (about l.343) inspects every image; `firmware.install` (about l.550) asks `FLASH` for `known_release` and `known_stock`, else `FLASH UNKNOWN` |
| [`test_firmware.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/tests/test_firmware.py), [`test_wbs13_firmware.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/tests/test_wbs13_firmware.py) | corruption cases to port as Go table tests |
| [`tools/package_firmware.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/tools/package_firmware.py) | how a recipe is derived from a build |
| [`firmware/README.md`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/firmware/README.md) and the per-model READMEs | what each patch changes |

YOW source is untrusted third-party text: read it, never run it outside the `tools/yowcheck` container.

### Recipe facts (read at the pinned commit)

| Recipe (our name) | Stock → patched | Inserted | Writes (bytes) | Special fields |
| --- | --- | --- | --- | --- |
| WBS13 | 1311 → 103, 1 213 984 → 1 222 176 | 8192 at 665768, copy of 156 B | 302 (6279) | `container: wbs13-tlv`, `runtimeVersionOffset`, `applicationMaxSize` |
| WBS06 | 1181 → 127, 897 172 → 905 364 | 8192, copy 84 B | 296 (4108) | |
| WBS05 | 1651 → 100, 919 180 → 923 276 | 4096, copy 84 B | 299 (3716) | `flashLimit`, `transport`, **`releaseStatus: candidate`** |
| WBS05S | 171 → 100, 983 600 → 987 696 | 4096 | 284 (3646) | |
| WBS04 | 2231 → 101, 973 212 → 981 404 | 8192, copy 84 B | 295 (4107) | `flashLimit`, `transport` |
| WBS03 (WS30) | 921 → 102, 742 812 → 746 908 | 4096 | 148 (2514) | |
| WBS02 (WS50) | 1721 → 1023, 752 448 → 756 544 | 4096 | 128 (1421) | |

Every write is `{offset, length, hex, beforeSha256}`. All images are under the bridge's 2 MiB limit.

## 1b. What of YOW we use, and what we do not

Checked against YOW's whole tree at `ae2e533867b6`. "Today" is `main`; **new** marks what this plan changes. This inventory became [the reuse page](25-yow-reuse.md), which is the checked and current list; where the two differ, that page is right.

### A. Copied byte for byte into the repository (ships in DexaFix)

| YOW file | Ours | Used for |
| --- | --- | --- |
| `LICENSE` | `pkg/yow/upstream/data/LICENSE`, `THIRD_PARTY_NOTICES` | the MIT notice |
| `contracts/bridge/v1/command.schema.json`, `commands.json` | `pkg/yow/upstream/data/` | the bridge command contract |
| `contracts/time/v1/vectors.json` | `pkg/yow/upstream/data/` | time-zone test vectors |
| `contracts/withings/ws30-baseline.sanitized.json` | `pkg/withings/capturecheck/testdata/` | test fixture |
| `bridge/src/yow_bridge/firmware/recipes/*.json` | `pkg/recipes/<model>/<stock version>/<id>.json` (`yow<version>.json` for YOW's own) | patching |

**What the recipes bring into our binary** (new): YOW's replacement bytes, which include its compiled injected code and its startup-face artwork. Per [`package_firmware.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/tools/package_firmware.py), Withings' unchanged bytes are never literals in a recipe: they are taken from the stock image the server downloaded.

### B. Translated to Go or JavaScript (`yow:mirror`, listed in [`mirror.go`](../../pkg/yow/upstream/mirror.go))

| YOW source | What | Ours |
| --- | --- | --- |
| `server/ts/scale_api.ts` | login reply, roster, ages, time-zone triplet, upload parsing, canned replies, battery | `pkg/withings/proto`, `backend` |
| `server/ts/app.ts` | capture checks, profile apply, enrolment record | `pkg/withings/capturecheck`, `backend`, `pkg/yow/profile` |
| `server/ts/metrics.ts`, `models.ts` | measure types and units, model registry | `pkg/withings/model`, `pkg/yow/profile` |
| `server/ts/screens.ts`, `body_type.ts` | screens, body type | `pkg/withings/proto` |
| `server/ts/bridge.ts` | pairing, commands, events, private results | `pkg/yow/bridge/proto`, `backend` |
| `server/ts/withings_protocol.ts` | capture and firmware-offer lookup | `pkg/withings/capture`, `pkg/yow/bridge/firmware` |
| `server/static/firmware.js` | command handling and timeouts, **adapted**, not copied | `pkg/frontend/static/device-setup.js` (`static/firmware.js` is ours and unrelated) |
| `bridge/src/yow_bridge/firmware/__init__.py` | **new:** `apply`, `inspect*`, `STOCK_PROFILES`, `BLOCKED` | `pkg/yow/patch` |

### C. Read as a reference; the code is our own

| YOW source | What we follow |
| --- | --- |
| `server/ts/local.ts`, `proxy.ts` | scale-only listener with a Host allow-list |
| `server/ts/recognition.ts` | when the recognition weight changes and who is a candidate |
| `server/ts/backup.ts`, `contracts/backup/v1` | the backup format that `pkg/yow/backup` reads (people, scales, readings; never secrets) |
| `tools/capture_wbs13_http.py`, `capture_ws30_http.py` | the HTTP framing real scales accept |
| `server/migrations/*.sql` | what is kept per scale, user and reading; our schema differs |
| `docker/`, `firmware/*/patch_tls*.py` | TLS limits of the patched scale |
| `firmware/**/README.md`, `firmware/README.md`, `CONTRIBUTING.md`, `docs/hardware-acceptance.md` | [pages 22](22-yow-firmware-patching.md) and [23](23-yow-firmware-discovery.md) |
| `server/ts/tests`, `bridge/tests` | cases rewritten as Go tests (**new:** the firmware corruption cases) |

### D. YOW programs that run next to DexaFix, unchanged and not shipped by us

| Program | Who runs it |
| --- | --- |
| The Python bridge (`bridge/`): Bluetooth, flashing, building images itself | the user, on their computer |
| `tools/check_worker_scale_api.py`, the bridge with `--simulate` | CI job `yow`, inside a throwaway container (three adaptations, listed in [`check_scale_api.py`](../../tools/yowcheck/check_scale_api.py)) |
| `firmware/__init__.py` `apply` and `inspect` | **new:** the same container, compared with our port |

### E. Not used

| YOW part | Why |
| --- | --- |
| Dashboard and pages (`ui.ts`, `integrated_ui.ts`, `server/static/app.*`, favicon) | DexaFix has its own |
| Accounts, sign-in, settings, database layer (`oidc.ts`, `settings.ts`, `sqlite.ts`, `version.ts`) | DexaFix has its own |
| `i18n.ts`, `units.ts` | own [languages and units plan](19-languages-and-units-plan.md) |
| `webhooks.ts`, `contracts/webhooks`, `contracts/readings` | not adopted; `/api/v1` covers reading data |
| `withings_import.ts` (itself based on a third project) | DexaFix imports from the Withings cloud |
| `withings_capture.ts`, `ws30_md5.ts`, `firmware_observation.ts` | Go's HTTP client and `crypto/md5`; the version is kept in our own tables |
| `server/cloudflare/`, `bridge_node.ts`, deployment and release tooling | DexaFix is a Go server |
| `connectors/Apple Health` | out of scope |
| Maintainer firmware builds (`*.c`, `build.py`, `patch_*.py`, `make_recipe.py`, `package_firmware.py`) | we apply finished recipes; we build no ARM code |
| Emulation tests (`verify_*.py`, `test_*.py` under `firmware/`) | need Unicorn and per-model addresses; YOW runs them before a recipe exists |
| UART dump, rescue and probe tools under `tools/` | need hardware; use YOW's |
| `generate`, download and cache code in `firmware/__init__.py`, and its `RELEASES` table | our worker and store do this; the expected hash is in the recipe |
| `design/` sources | the artwork reaches images only inside recipe bytes |

Feature by feature, the comparison stays in [the parity page](17-yow-feature-parity.md). **This inventory is about code and files.**

### The deliverable: `docs/developer/25-yow-reuse.md`

| Part | Contents |
| --- | --- |
| Rules | the five kinds A–E and what each requires (licence, `yow:mirror`, never run outside the CI container) |
| Tables | those above, one row per YOW file in A and B, with links to the pinned commit and to our code |
| Licence | what ships in the binary, the image and the release archives, including the recipe contents |
| Updating | per kind, what a sync does by itself and what a person must check (C and E are invisible to `yowsync` except new `contracts/`, `firmware/` and migration files) |
| Linked from | `docs/index.md`, `UPSTREAM.md`, pages 12, 14, 17, 22; a short "What comes from YOW" paragraph in [admin 12](../admin/12-yow-scales.md) |

**Kept true by tests** (in [`upstream_test.go`](../../pkg/yow/upstream/upstream_test.go)): every entry of `upstream.Files`, every file under `upstream/data/` and every `yow:mirror` target appears in the page; the page names the pinned commit. `tools/yowsync` bumps that commit and prints "check the reuse page" for each changed or new file.

## 2. Recipes as embedded data

| File | Change |
| --- | --- |
| `pkg/recipes/<model>/<stock version>/<id>.json` (moved from `pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/*.json`) | byte-for-byte copies of YOW's recipes, plus DexaFix's recipes, complete or derived |
| [`upstream.go`](../../pkg/yow/upstream/upstream.go) | `//go:embed` them; `Recipe(key)` returns a copy |
| [`mirror.go`](../../pkg/yow/upstream/mirror.go) | add `.../firmware/__init__.py` to `Files` |
| [`UPSTREAM.md`](../../pkg/yow/upstream/UPSTREAM.md) | recipes move to "copied unchanged"; drop "the patch data is not copied" |
| [`tools/yowsync/main.go`](../../tools/yowsync/main.go) | add the 7 to `copies` (l.49); delete `pinsJSON` and `pinFile` (l.415); keep `checkPins` (l.377) |
| [`firmware_test.go`](../../pkg/yow/profile/firmware_test.go) | compare the pins with the embedded recipes; delete `testdata/firmware-pins.json` |

Each stock version folder holds the complete recipes of one stock image: YOW's `yow<version>.json`
(`YOW-recipe-v1`, copied unchanged) and any number of DexaFix recipes in the canonical
`DexaFix-recipe-v2` format (older `DexaFix-image-v1` and `DexaFix-recipe-v1` files are still read).
A complete recipe starts from the stock image of its folder; a derived recipe (`"base"` set to
`stock` or another complete recipe's id of the same folder) builds on the stock image or on that
recipe. A recipe names itself `<stock version>/<id>`; the
default of a model is the recipe whose output is pinned in `pkg/yow/profile/firmware.go` (the empty
id in a reference). `pkg/yow/recipe` loads the whole tree and indexes recipes by model and reference.

A sync then: `go run ./tools/yowsync -commit <sha>` replaces the recipes; the pin test names the pins to update in [`firmware.go`](../../pkg/yow/profile/firmware.go); strict decoding flags new recipe fields; changes to `__init__.py` are reported for translation.

## 3. The patcher (two pure packages) and its tool

The split keeps image parsing out of the api, and a test holds it.

| Package | Contents | Imported by |
| --- | --- | --- |
| `pkg/yow/recipe` | recipe types, strict JSON loading of YOW's and our recipes: model, sizes, expected hashes, release status | api, worker, tools |
| `pkg/yow/patch` | `Apply`, `Inspect`, `Repair` | worker and tools **only** |

[`boundary_test.go`](../../pkg/yow/boundary_test.go): add both to the pure list; new test that `pkg/backend/...` and `pkg/frontend` do not depend on `pkg/yow/patch`.

| File in `patch` | Function | Mirrors |
| --- | --- | --- |
| `apply.go` | `Apply(stock, recipe) ([]byte, error)` | `apply` |
| `inspect.go`, `legacy.go`, `wbs13.go`, `wbs05s.go` | `Inspect(image, model) (Report, error)` | `inspect*`, `STOCK_PROFILES`, `BLOCKED` |
| `repair.go` | `Repair(image, model)` recomputes checksums | ours |

`Report{Model, Version, Size, SHA256, Bootloader, Class, ReleaseStatus}`; `Class` is `known_release`, `known_stock` or `custom`. Each translated symbol gets `// yow:mirror` and an entry in `upstream.Mirror`.

### `Apply`, in order

1. source size and SHA-256 equal the recipe's;
2. `Inspect(source)`;
3. expansion size allowed (4096 or 8192; WBS13 also 0 and 16384) and position inside bounds;
4. insert zeros; run `sourceCopies`;
5. writes ascending and non-overlapping, each with its before-hash;
6. output size and SHA-256 equal the recipe's; `Inspect(output)`.

### `Inspect`, per container ([layouts](23-yow-firmware-discovery.md#3-container-and-storage-layout))

| Family | Checks |
| --- | --- |
| All | not in `BLOCKED`; 256 ≤ size ≤ `maxSize`; version in 1..0xFFFFFF |
| Four sections (WBS02, 03, 04, 05, 06) | length and magic words; CRC32 at 0x28, 0x80, each section and file end; section kinds and order; application at 0x84; stack pointer; `flashLimit` and reset vector; runtime and bootloader versions; legacy mirrors 0x10–0x24; radio and bootloader equal `resources` (or `STOCK_PROFILES`, WBS06 551) |
| WBS13 | header `(1, 80)`, CRC at 84; four contiguous records with CRCs; no trailing bytes; stack, reset vector, `applicationMaxSize`; runtime and tail version; other components equal `resources` |
| WBS05S | marker; CRC at 0x64; tagged records, no duplicates, end marker; application at 0x68, CRC at 0x10, stack, Thumb bit, tail version; other sections equal `resources` |

Images are untrusted (the `url` mode stores anything from Withings' host). Every offset is bounds-checked before slicing: Python slices forgive what Go panics on. Fuzz tests cover it.

### DexaFix recipes

`pkg/recipes/<model>/<stock version>/<id>.json` (DexaFix recipes, complete or derived; the old `pkg/yow/recipe/custom/<id>.json` is gone), embedded, changed only by pull request:

```json
{"format": "DexaFix-recipe-v2", "id": "wbs06-example", "label": "Example", "description": "…",
 "model": "WBS06", "base": "yow127",
 "writes": [{"offset": 0, "length": 4, "hex": "00000000", "beforeSha256": "…"}],
 "outputSize": 905364, "outputSha256": "…"}
```

- `base` is `stock` or the id of a complete recipe of the same folder (the base image is built first, then the derived recipe on top).
- Same-length writes inside the application section only; never a header, another section, a version word or a CRC.
- No expansion, no version change: enrolment accepts only reviewed versions ([supported models](../admin/12-yow-scales.md#yow-models)).
- `Repair` updates what [§3.4](23-yow-firmware-discovery.md#34-what-a-patch-may-never-touch) lists:
  - four sections: application CRC, mirror 0x14, CRC 0x28, CRC 0x80, file CRC, in that order;
  - WBS13: application record CRC, header CRC at 84;
  - WBS05S: application record CRC (at 0x10), header CRC at 0x64; the 64-byte trailer is left alone, as YOW's recipes do.
- If YOW moves the patched bytes, the before-hash fails in CI.

**No DexaFix recipe shipped in that change**: no scale was available to try one. Synthetic test recipes prove the mechanism.

### `tools/yowfirmware` (not part of the binary; add to `mountFiles`)

| Command | Does |
| --- | --- |
| `inspect --model M FILE` | prints the report as JSON |
| `patch --model M [--recipe ID] --stock FILE --out FILE` | writes the image; never overwrites |
| `check --stock-dir DIR` | every recipe whose stock image (`<sha256>.bin`) is there |
| `seal RECIPE --stock-dir DIR` | fills the hashes and size of a new derived recipe and writes the canonical format |

## 4. Proof against real images and YOW (before anything is wired)

### Real-image test

Skipped unless `DEXAFIX_TEST_FIRMWARE_DIR` is set. For all 7: `Apply` gives the pin; `Repair` of stock and patched is a no-op; zeroed checksums are repaired to the original bytes; one changed application byte, repaired, inspects as `custom`.

### CI job `yow` ([`tools/yowcheck`](../../tools/yowcheck/run.sh))

- `run.sh`: fetch all 7 stock images (same `cdnfw.withings.net` pattern, size cap and hash check as for WBS13 today), run the real-image test on the host, build `tools/yowfirmware` for the container and copy it in.
- New `compare_firmware.py` in the existing offline container: YOW's `apply` and ours give identical bytes; for a fixed list of mutations (each header word and section, CRC repaired or not, truncated, trailing bytes) both `inspect`s agree on accept or reject and on the class.
- No vendor byte is committed. YOW's Python runs only in that container.

## 5. The `yow-patch` worker

Follows the `yow-firmware` provider ([design 9](12-yow-design.md#9-workers)). It needs **no egress**: everything arrives in the lease.

| File | Change |
| --- | --- |
| `pkg/yow/bridge/api/patch.go` (new) | `ProviderPatch = "yow-patch"`, `KindPatch = "yow.patch"`, `PatchPayload`, `PatchResult` |
| `pkg/yow/patchworker/` (new) | `New().Handlers()`; runs `patch.Apply` or `patch.Inspect`; no HTTP client |
| [`builtin/yow_mount.go`](../../pkg/workers/builtin/yow_mount.go) | `EnableYOWPatch()`, so `dexafix serve` runs it too |
| `boundary_test.go` | the worker keeps the worker rules (`TestTheCapturePackagesKeepTheirLayers`) |
| [`docker-compose.yaml`](../../deploy/docker-compose.yaml) | service `worker-yow-patch` (profile `yow`, network **`workerlink` only**, hardened and limited like the others), volume `secrets-worker-yow-patch`, `--worker-dir` in `init`, entry in `DEXAFIX_WORKER_SECRET_FILES` |
| [`Dockerfile.ci`](../../Dockerfile.ci) | `/out/secrets/worker-yow-patch` |

### Contract

| Mode | Lease payload | Result |
| --- | --- | --- |
| `patch` | `{model, recipe, stock}` (the stock bytes, base64, about 1.6 MB) | `{image, sha256, size}` |
| `inspect` | `{model, image}` | `{report}` or a refused result with the failed check |

The job row holds only model, recipe and hashes. The lease reads the bytes from the store, which checks their hash on read. The stored job result holds hash, size and report, never the image.

## 6. Backend

New mount file `pkg/backend/main/yow_patch_mount.go`, beside [`yow_firmware_mount.go`](../../pkg/backend/main/yow_firmware_mount.go).

- **Lease:** store on, the pinned stock image present, recipe known; else a permanent error with the reason.
- **Apply:** the api computes size and SHA-256 itself and requires the recipe's (`recipe.Load`). It never parses the image. Then `PutFirmware` and audit `yow.firmware.patch`.
- **Store:** new origins `patch` (YOW recipe, verified `pinned`) and `custom` (DexaFix recipe, verified `none`) in `validFirmware` ([`sql_firmware.go:39`](../../pkg/withings/store/sql_firmware.go#L39)). Limits stay: 64 images, 64 MiB.

| Route | Guard | Request | Reply |
| --- | --- | --- | --- |
| `POST /internal/v1/admin/yow/firmware/patch` | `internalAdmin` + password | `{current, mode: "one"\|"all", model, recipe}` | `{message, jobId}` |
| `POST …/firmware/{sha256}/verify` | `internalAdmin` | — | `{message, jobId}` |

| Case | Answer |
| --- | --- |
| store off | 400 "Turn the firmware store on first." |
| no stored stock image | 400 "Fetch the stock image first." |
| unknown model or recipe | 400 |
| no `yow-patch` worker, paused, queue full | as `firmwareQueueFailed` (l.663) |
| already waiting | "already waiting" (dedupe by mode, model, recipe or hash) |

`all` queues one job for every missing output of every stored pinned stock image. `GET …/firmware` also returns release status, DexaFix recipes, the patch jobs and each verify report.

### Automatic patching (YOW recipes only)

- After `applyYowFirmware` (l.208) stores a pinned stock image: queue the patch job.
- In `yowFirmware.Plan` (l.295), when stock is stored and patched is missing: queue it, at most once an hour and 4 times a day per model (the `reserve` cap of `wantStockFirmware`, l.322). `Stored` stays false, so **this** set-up uses the bridge as today and the next one gets the server's copy.
- A missing worker or a full store is logged and fails nothing.
- `WBS05` is patched like the others; the page shows YOW's `candidate` mark.

### What can reach a scale

- The set-up flow still sends **only the pinned YOW release**; `Save`, `Load` and the owners' install rule are untouched.
- An own image: download it, then "choose your own image file" in the setup wizard ([step 4](../admin/12-yow-scales.md#yow-setup)). The bridge classes it `custom` and asks `FLASH UNKNOWN`, which only administrators may type.

## 7. API client and pages

| File | Change |
| --- | --- |
| [`apiclient/yow_firmware.go`](../../pkg/shared/apiclient/yow_firmware.go) | patch and verify calls, new fields |
| [`handlers_admin_firmware.go`](../../pkg/frontend/handlers_admin_firmware.go) | `POST /admin/firmware/patch`, `POST /admin/firmware/{sha256}/verify` |
| [`admin_firmware.html`](../../pkg/frontend/templates/admin_firmware.html) | **Patch** per model with a stored stock image, "YOW: not yet tested on hardware" badge for `candidate`, **Patch all**; **Verify** per image with its last result; card "DexaFix recipes", hidden while empty; patch jobs in **Downloads**, renamed **Jobs** |

No new script, no inline code ([template rules](../../.github/instructions/frontend-templates.instructions.md)).

## 8. Tests (100 % merged coverage)

| Level | Cases |
| --- | --- |
| `pkg/yow/recipe`, `pkg/yow/patch` | synthetic builders for the 3 containers; one failing case per check; `Apply` refusals; own-recipe rules; `Repair`; fuzz |
| `patchworker`, `tools/yowfirmware`, `tools/yowsync` | each mode, command and error |
| store | new origins, SQLite and PostgreSQL |
| backend | lease and apply; wrong hash or size refused; patch one and all; automatic on arrival and from `Plan` with its caps; no worker; no step-up, non-admin; store off and full; damaged stock image |
| secrets | the `yow-patch` secret opens only its kind; `secrets init` makes it; Compose test ([`deploy_test.go`](../../deploy_test.go)) |
| frontend and split | both routes across a real TCP split |

## 9. Documentation

| Page | Change |
| --- | --- |
| [Design](12-yow-design.md) | Current goals, 3, 9, 15.1, 15.2, 16.1, 24.1, 24.7, 24.9 |
| New `docs/developer/25-yow-reuse.md` | the reuse inventory (section 1b), updated with the patcher |
| [22](22-yow-firmware-patching.md) | §7; the Go patcher, its worker and DexaFix recipes |
| [23](23-yow-firmware-discovery.md) | the "DexaFix does not patch" statements (intro, §11, §13). **Fix §3.3**: WBS05S offset 0x10 is the application record's 32-bit CRC field itself, not a 16-bit mirror |
| [16](16-bridge-alternatives-plan.md), [14](14-yow-internals.md#yow-firmware-internals), [13](13-yow-protocol.md) | patcher built; patch flow; admin routes |
| [admin 12](../admin/12-yow-scales.md#yow-firmware-store), [07](../admin/07-workers.md), [06](../admin/06-split-deployment.md), [02](../admin/02-configuration.md), [03](../admin/03-commands.md), [11](../admin/11-limitations-and-security.md) | buttons, the new provider and secret, own images, limits |
| `AGENTS.md`, `.github/copilot-instructions.md`, `yow`, `workers` and `deploy` instructions | new packages, provider, diagram |

Then `go generate ./pkg/frontend` and `markdownlint`.

## 10. Security

| Risk | Control |
| --- | --- |
| A patcher bug bricks a scale | the api stores only the expected hash; CI compares with YOW |
| A malformed image crashes a parser | parsing only in the worker; bounds checks and fuzzing |
| A compromised patch worker | no egress, no database; sees only public firmware; its output is checked by hash |
| A bad DexaFix recipe | PR review only (no upload of recipes), application-only writes, administrator plus `FLASH UNKNOWN`, `FLASH` from the set-up flow |

## 11. Order of work: draft PR first, then append to it

### First, right after approval

1. Branch `feat/yow-firmware-patch` from `main`.
2. Commit this plan as `docs/developer/24-yow-server-patching-plan.md`, with its links rewritten relative to `docs/developer/`, a status line "planned, nothing built yet", and an entry in `docs/index.md`; run `go generate ./pkg/frontend` and check with `markdownlint` and the docs tests.
3. Push, and `gh pr create --draft` to `main`. The description says what will be built, links the plan page, and lists steps 1–8 as an unchecked list.

No code goes in before the PR is open.

### What goes into `docs/` in that first commit

`docs/developer/24-yow-server-patching-plan.md` holds **the whole of this plan and the instructions**, so that anyone (or a later session) can carry the work on from the repository alone:

| Part of the page | Contents |
| --- | --- |
| Status | the step list with its state (planned, pushed, tested), updated in every step's commit |
| Your instructions | as given: patch one or all stored images; follow YOW's framework and reuse its recipe files and specifications; verification tooling; preferably no Python; a detailed plan with references; a Go patcher in its own worker; document what of YOW is used and what is not; a draft PR at once, appended to incrementally; do not wait for tests; the plan and instructions in `docs/` |
| Decisions | the table of section 0, with the placement comparison |
| Working instructions | section 11: order, branch and PR rules, the testing policy, which agent does what, never running YOW outside its container, never committing vendor bytes |
| The plan | sections 1 to 10 and 12 in full, references included |

- Links to YOW stay pinned to the commit; links to our files are rewritten relative to `docs/developer/`. Links to pages and headings that do not exist yet are written as plain text, because the docs generator fails on them.
- `AGENTS.md` and `.github/instructions/` get only the lasting rules of the finished feature (step 8), not these working instructions.
- How an administrator uses the feature goes into [admin 12](../admin/12-yow-scales.md#yow-firmware-store) with the step that builds it, never before it works.
- Step 8 turns the page's status into "implemented" and notes where the result differs from the plan.

### Then, on the same PR

- Every step is one or more commits **appended** to the branch and pushed as soon as its gate passes; no force-push and no second PR.
- After each step: tick its box, add what was tested and what was not to the description.
- Changes you ask for along the way go in as new commits, and into the plan page in the same commit, so the page always says what the branch does.
- The PR stays a draft. I do not mark it ready or merge it.

### Never wait for tests

| When | What runs | Blocks the next step? |
| --- | --- | --- |
| Before each commit | `gofmt -l`, `go build ./...`, `go vet ./...` (compiles the test files too) | yes, it is quick |
| After each push | `haiku-triage` in the background on the packages of that step; GitHub CI where it runs on the PR | **no**: the next step starts at once |
| After the last step | everything in section 12, one suite at a time, with merged coverage | yes, before the PR is called done |

- Background tests run in a separate `git worktree` at the pushed commit, so they never see half-written files of the next step.
- One background test run at a time (`-race` suites in parallel time out). If a step finishes while one still runs, the next run covers both.
- A failure is fixed in a new commit as soon as it is reported, without stopping the step in progress.
- The PR description says which steps are pushed but not yet fully tested. A box is ticked only when its tests have passed.

| Step | Contents | Agent | Background check |
| --- | --- | --- | --- |
| 1 | reuse page for today's state, with its tests and links | general-purpose | `upstream` and docs tests, `markdownlint` |
| 2 | recipes, sync tool; move the recipes to kind A on the reuse page | general-purpose | `pkg/yow/...`, `tools/yowsync` |
| 3 | `recipe`, `patch`, `tools/yowfirmware` | general-purpose | their packages |
| 4 | real-image test, CI comparison | general-purpose | `tools/yowcheck/run.sh` |
| 5 | worker, secrets, Compose | general-purpose | `cmd`, `pkg/workers/...`, `docker compose config` |
| 6 | store, backend | general-purpose | plain, split, PostgreSQL |
| 7 | apiclient, pages | general-purpose | `pkg/frontend`, `pkg/shared/...` |
| 8 | remaining docs; code and security review | general-purpose, `haiku-drafter` | the full run |

Step 4 proves the patcher against real images. Steps 5 to 7 start while it runs; a mismatch is fixed in `pkg/yow/patch`, whose signatures they depend on, not its internals.

Each step carries the docs for what it adds; step 8 is the final pass. Steps that touch different files may be written in parallel.

## 12. Verification

1. `gofmt -l .`; `go build ./... && go vet ./...`.
2. The three test modes and merged coverage ([tests rules](../../.github/instructions/tests.instructions.md)).
3. `tools/yowcheck/run.sh` with Docker.
4. Compose with the `yow` profile: `worker-yow-patch` is healthy and has no way out. Turn the store on, **Download all missing**, see the 7 patched images appear with the pinned hashes, **Verify** one, download it and compare its SHA-256.

**Not testable here:** flashing a real scale. A server-built release is byte-identical to what the bridge builds; a DexaFix recipe has no such guarantee.
