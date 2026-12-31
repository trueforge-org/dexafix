# How YourOwnWeigh patches firmware

This page explains **how [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) turns a
stock Withings scale firmware image into a patched one** that syncs to a server of the owner's
choice. YOW's Python bridge patches on the user's computer; DexaFix no longer supports it (design
goal 18) and hands the images its own bridge needs to that program. The DexaFix server stores and hands images to
the bridge, and can also build YOW's patched image from a stored stock image (design
[section 24.7](12-yow-design.md#247-firmware-store), [the Go port](#yow-firmware-go-port)). This page is
here so that a DexaFix maintainer who looks after the firmware store, the pins
in `pkg/yow/profile/firmware.go` and the YOW sync (`tools/yowsync`) understands what those images
are and how they came to be.

Its companion, [Finding what to patch](23-yow-firmware-discovery.md), covers the reverse engineering
behind the patches and how a new model is added.

## Source and attribution

Everything below is read from YOW's own open (MIT) repository: the per-model `firmware/<model>/`
directories and their `README.md` files, `firmware/README.md`, `firmware/Hostname-DNS-limits.md`,
`bridge/src/yow_bridge/firmware/__init__.py` (the compiler-free generator and image inspector) and
`tools/package_firmware.py` (the recipe packager). It is paraphrased, not quoted, in keeping with
the rule in [`UPSTREAM.md`](../../pkg/yow/upstream/UPSTREAM.md): DexaFix copies only data files and
directly translates marked symbols, and credits nothing that is Withings' protocol or our own
design. **No stock firmware bytes are reproduced here**, only structure and the pinned metadata
DexaFix already keeps.

The links point at YOW's pinned research commit
[`d5dcefd`](https://github.com/tomanthony/YourOwnWeigh/tree/d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5),
as [design section 1.1](12-yow-design.md#11-yow-sources-consulted) does. The code DexaFix ships
follows the commit named in [`UPSTREAM.md`](../../pkg/yow/upstream/UPSTREAM.md).

## 1. The shape of a patch

A YOW firmware image is a **stock Withings image with a small, bounded set of byte-level changes**,
not a new program. The patcher starts from the exact stock image for one model and one firmware
version, applies the changes, and re-computes the container checksums so the result still validates.

Crucially, **almost nothing is replaced**:

- The bootloader, the radio/Bluetooth firmware and the Wi-Fi firmware stay **byte-for-byte
  identical** to stock. The patcher refuses to run if any of them would change.
- Most of the application stays identical too. The patch adds one small, zero-filled **extension
  region** to the application (a few kilobytes) for its own code, plus a handful of fixed-offset byte
  replacements at located sites.

Because the changes are so contained, YOW can pin the exact SHA-256 of the output and treat any
deviation as a build error (section 4). DexaFix mirrors those pins in `pkg/yow/profile/firmware.go`.

## 2. What the patch changes, and why

From the table in `firmware/README.md` and the per-model `README.md` files, every supported model's
patch does the same four things (a model only does the TLS work if it syncs over HTTPS):

| Change | Purpose |
| --- | --- |
| **Owner-configurable server host + transport** | A new, persistent setting (a Bluetooth command and two added storage records) names the host the scale syncs to, and whether over HTTP or HTTPS. The stock code is redirected to read this setting instead of the factory Withings host. This is the whole point: the scale uploads to the owner's server. The wire protocol to that host is unchanged (it is still Withings' scale protocol). |
| **Startup screen** | The stock boot "Hello" bitmap is swapped for YOW's own smiley artwork. Cosmetic, but it also lets an owner tell at a glance that a scale is running YOW firmware. On WBS13 this is a native-resolution redraw; on the older models it is a same-size bitmap swap. |
| **Vendor OTA suppression** | The stock firmware can be told by its sync server to download and flash a new image over Wi-Fi (the `syp.blc`/`syp.sha1` offer fields, [design section 2](12-yow-design.md#2-supported-models)). The patch neutralises that path so a server can never push firmware to the scale this way. On most models the call is removed unconditionally; on WBS13 it is cleared whenever an owner server is configured. Bluetooth OTA (section 5) is a separate mechanism and stays available. |
| **Widened TLS (HTTPS models only)** | Stock TLS is pinned to Withings' own certificate and a narrow set of parameters. For the scale to reach an ordinary server, the patch broadens the offered signature schemes, accepts a server that declines max-fragment-length negotiation, and raises the encrypted-record size limit. |

**The HTTPS trade-off, stated plainly.** The widened TLS **encrypts but does not authenticate** the
server: no certificate chain, hostname or `CertificateVerify` signature is checked once an owner
server is selected. Anyone who can redirect the scale's traffic can pose as the server. This is the
same limitation DexaFix already documents and accepts for YOW traffic in
[design section 15.2, threat S9](12-yow-design.md#152-threats-and-controls), and in
[`docs/admin/11-limitations-and-security.md`](../admin/11-limitations-and-security.md). The HTTP-only
models (WS-30, WS-50) are worse still: login hash and readings travel in clear text, so they belong
on a LAN only.

## 3. Container formats

A patch has to keep the image structurally valid, because the scale's own bootloader checks the
container before it installs anything (section 4). Three container families are in use. The field
layouts below come from YOW's own image inspector (`inspect`, `inspect_wbs13`, `inspect_wbs05s` in
`bridge/src/yow_bridge/firmware/__init__.py`); [the discovery page](23-yow-firmware-discovery.md#3-container-and-storage-layout)
gives them in full with the per-image offsets and sizes.

| Family | Models | Shape (summary) |
| --- | --- | --- |
| **Legacy four-section** | WBS02/WS-50, WBS03/WS-30, WBS04, WBS05, WBS06 | A header with the whole-file length, type/magic words and CRC-32s over the header and the section table; four fixed 20-byte section records (application, then radio/Wi-Fi/bootloader); a whole-file CRC-32 in the last four bytes. |
| **TLV (WBS13)** | WBS13 | An 88-byte TLV header with four component records (application, bootloader, STM32 wireless firmware, Wi-Fi resource) carrying each component's offset, size, CRC-32 and version, and a header CRC-32 over the first 84 bytes. |
| **Tagged-section (WBS05S)** | WBS05S | A marker word, a variable count of 20-byte section records keyed by a tag (application, bootloader, Wi-Fi, Bluetooth), a 16-byte end marker, a header CRC-32 and a 64-byte trailer. |

In every family: the **non-application sections** (radio, Wi-Fi, bootloader) must match the stock
baseline by SHA-256, and the **version words and CRC-32s** that describe the application must be made
internally consistent after the edit, or the bootloader rejects the image. Growing the application
shifts the later sections' offsets, which the inspector accounts for.

## 4. Why no signature blocks a patch

The reason a byte-edited application is accepted at all is that **the scale's bootloader validates
container structure and checksums, not a cryptographic signature**. YOW established this by running
the original bootloader's own validation and copy routines under emulation: an unmodified image is
accepted, a one-byte application change with stale CRCs is rejected, and the same change with the
descriptor version and CRC-32s repaired is accepted again.

This is already written up in DexaFix's own
[OTA firmware plan, section 2](20-ota-firmware-plan.md), from the same emulation evidence;
[the discovery page](23-yow-firmware-discovery.md#6-emulation-before-hardware) gives the emulation
table. It is a finding from emulating observed behaviour, not from reading the bootloader's intent:
no bootloader source exists to confirm the omission is deliberate rather than merely unobserved.

## 5. The patch pipeline: maintainer build and portable recipe

YOW produces each image two ways, and requires them to agree byte-for-byte.

**The maintainer build** (`firmware/<model>/<version>/build.py` plus `patch_*.py` and `*.c`). A
maintainer compiles the small injected code (C and a little assembly, built with Clang for the ARM
Cortex-M target) and assembles the patched image: insert the zero-filled extension, copy any needed
stock table into it, apply the located byte replacements, swap the startup bitmap, recompute every
CRC, and remap the version word. The build asserts the stock image's hash first and the output's
pinned hash last; unexpected compiler output fails rather than silently shipping a different image.
This path needs a compiler and is run only by maintainers.

**The portable recipe** (`bridge/src/yow_bridge/firmware/recipes/<MODEL>.json`, applied by `apply()`
in `bridge/src/yow_bridge/firmware/__init__.py`). The recipe is a compiler-free description of the
exact same edit, as JSON:

- the stock image's URL, size and SHA-256, and the output size and SHA-256;
- the expansion offset and size (one zero-filled block of 4, 8 or, for WBS13, up to 16 KiB);
- for some models, one copy of a stock table into the expansion (source offset, destination offset,
  length);
- a list of byte **writes**, each with its offset, length, the replacement bytes as hex, and the
  SHA-256 of the bytes it replaces (so a write refuses if the stock bytes are not what the recipe
  expected).

`apply()` downloads the stock image (refusing any CDN redirect), checks its hash and length, inserts
the expansion, performs the copies and writes in order, then checks the result's size and SHA-256
against the pin and runs the full inspector over it. An end user's bridge thus reproduces the exact
maintainer image with no compiler, applying only the recipe's declared edits. `tools/package_firmware.py`
is what emits a recipe from a reviewed maintainer build.

This is almost exactly the "server-side Go patcher" that DexaFix's own
[bridge-alternatives plan](16-bridge-alternatives-plan.md#server-side-go-patcher) sketches (an
`Apply`/`Inspect` pair driven by the same recipes). That remains a proposal; see section 7.

## 6. Per-model summary

Versions, transports and hostname limits per supported model, from the per-model `README.md` files,
`firmware/README.md`, `CONTRIBUTING.md`'s "Known Firmware Versions" table and the recipe `RELEASES`
map. This expands the wire-protocol table in
[design section 2](12-yow-design.md#2-supported-models) with the firmware-build facts; it does not
repeat the protocol detail.

| Model | Stock → patched | Container | Transport | Bluetooth | Host limit | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| **WBS13** Body Smart | 1311 / bl 2 → 100–103 | TLV | HTTP + HTTPS | BLE | 48 B | Richest container and the only own-TLS-client-identity story (section 4 of the discovery page). The application is grown by 8192 bytes; v103 adds a native-resolution startup face over v100's protocol patches. |
| **WBS06** Body | 1181 / bl 4 → 127 | legacy 4-section | HTTP + HTTPS | BLE | 48 B | The reference port the others copy from; 8192-byte expansion. |
| **WBS04** Body Cardio | 2231 / bl 12 → 100–102 | legacy 4-section | HTTP + HTTPS | BLE | 48 B | Ported from the byte-identical WBS06 build; a larger WPP reply struct and an application that spans past the 512 KB flash ceiling (the recipe carries a higher `flashLimit`). Emits PWV and vascular age besides the usual composition. |
| **WBS05** Body+ | 1651 / bl 6 → 100 | legacy 4-section | HTTP + HTTPS | BLE (also Classic) | 48 B | Limited application flash: the injected code is size-optimised to fit one 4 KiB extension. |
| **WBS05S** Body+ | 171 / bl 8 → 100 | tagged-section | HTTP + HTTPS | BLE | 48 B | A later Body+ with its own container and WPP UUIDs; owner host written straight into the stock host record, with a setup-window gate on writes. |
| **WS-30 / WBS03** | 921 / bl 15 → 102 | legacy 4-section | **HTTP only** | Classic (SPP) | 59 B | MD5 login, clear-text LAN sync; the roster stays on the scale. |
| **WS-50 / WBS02** | 1721 / bl 12 → 1023 | legacy 4-section | **HTTP only** | Classic (SPP) | 59 B | MD5 login; the server delivers the roster in the session reply. |

Stock images come from Withings' CDN at the per-model URLs in YOW's `CONTRIBUTING.md`; the sizes and
hashes are pinned there, in each model's `README.md`, in the recipes and in DexaFix's
`pkg/yow/profile/firmware.go`.

## 7. What DexaFix copies, and what it does not

DexaFix copies the seven recipes byte for byte into `pkg/recipes/<model>/<stock version>/<id>.json` (`yow<version>.json` for YOW's own), with the patch data
(the literal replacement bytes), and keeps the **pins** (per model, the stock and patched version,
size, SHA-256 and the stock URL) in `pkg/yow/profile/firmware.go`, with a test that keeps them equal to
the recipes. The server applies the patch data with [the Go port](#yow-firmware-go-port). It compiles
no firmware. Whatever built a patched image, the store takes it under YOW's release only when it has the
pinned size and hash ([design section 24.7](12-yow-design.md#247-firmware-store)). What else DexaFix uses of YOW is in
[What DexaFix uses of YourOwnWeigh](25-yow-reuse.md).

## 8. The Go port {#yow-firmware-go-port}

DexaFix has a Go translation of YOW's `apply` and `inspect` in
[`pkg/yow/patch`](../../pkg/yow/patch), with the recipes loaded by
[`pkg/yow/recipe`](../../pkg/yow/recipe). The `yow-patch` worker
([`pkg/yow/patchworker`](../../pkg/yow/patchworker)) runs it for the
[Firmware page](../admin/12-yow-scales.md#yow-firmware-patch) and for automatic patching, and the
developer tool [`tools/yowfirmware`](../../tools/yowfirmware/main.go) inspects and patches image files
with it. The worker is the only server process that parses a firmware image; a test keeps the api and
the web from importing the package.

### DexaFix recipes {#yow-firmware-own-recipes}

Besides YOW's and OpenThings' recipes there can be DexaFix recipes, complete or derived, one JSON
file each in `pkg/recipes/<model>/<stock version>/<id>.json`, embedded in the binary and changed
only by pull request. Who wrote a recipe is its provenance: YOW, OpenThings or DexaFix. A complete
recipe starts from the stock image. A derived recipe has `base` set to `stock` or the id of another
complete recipe in the same folder, and writes bytes of the application section on top of the stock
image or of that base's image, never over a version word or a checksum, and keeps the size and the
version. The checksums are recomputed, and the result must have the recipe's size and SHA-256 and
inspect as `custom`. `yowfirmware seal` fills a derived recipe's hashes and writes the canonical
`DexaFix-recipe-v2` format; older `DexaFix-image-v1` and `DexaFix-recipe-v1` files are still read
with the same meaning.

It differs from YOW's code on purpose in three ways: a recipe's hexadecimal with whitespace is
refused, negative offsets are rejected (no real recipe has either), and the report has no `releaseId`.

The CI job `yow` ([`tools/yowcheck/run.sh`](../../tools/yowcheck/run.sh)) compares the two on the real stock
images of all seven recipes, inside its container: the patched bytes must be identical, and both
checkers must agree on a fixed list of changed images. No image is committed.

### WBS08 recipes and stock inspection {#yow-firmware-stock-only}

The Body Scan (WBS08) has two complete DexaFix recipes, both marked candidate, and can be set up
from the DexaFix bridge (its stock image is stored by uploading it on the Firmware page, since no
release is pinned for the model): `pkg/recipes/WBS08/3201/df1.json` clears only the
server-certificate verifier and reports version 3201; `pkg/recipes/WBS08/3201/df2.json` also adds
the BLE owner-host command and host hooks, expands the application by 4096 bytes and reports 3202
([how it works](31-stock-tls-verification.md#wbs08-body-scan-stock-3201)). Its listed stock image,
version 3201 (1,325,892 bytes), with SHA-256
`35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784`, is recognised as
`known_stock` with bootloader 12. Inspection without a recipe accepts only this stock image; any
other WBS08 image is refused:

```bash
go run ./tools/yowfirmware inspect --model WBS08 wbs08_3201_stock.bin
```

The WBS08 container has a 44-byte preamble and four tagged sections (application, bootloader,
Wi-Fi, Bluetooth); the inspector checks their bounds, CRCs and accounting before requiring the
exact size and SHA-256. The stock image is not committed: keep it outside the repository and pass
its path to the command. The source of the `df2` injection module and the script that regenerates
its recipe are in [`tools/yowfirmware/wbs08`](../../tools/yowfirmware/wbs08/README.md).
