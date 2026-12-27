# 01 — Container format and byte map

Static analysis only. Every value below was read from the raw image
`firmware-files/wsm02_1531_stock.bin` (863 768 bytes,
SHA-256 `d58bbd24cd2dbff5362450216f64e3a6827dd880c9ff48e05fd9524a34e68f26`)
and cross-checked against `firmware-files/wsm02_1531_stock/evidence/sections.json`
and against DexaFix's own parser logic in `pkg/yow/patch/legacy.go`.

All multi-byte fields are **little-endian**. Markings: **observed** = read from
bytes; **inferred** = deduced; **unknown** = not determined.

## 1. Container type — observed

Legacy **four-section** Withings container, identical in layout to the other
legacy stock images in this repository (WBS03/WBS04/WBS06/WSM01/WSM02-6201).
Structure: a 0x84-byte header, four concatenated payload sections (each
4-byte-aligned by up to 3 pad bytes), and a 4-byte whole-file CRC trailer.

The format matches `patch.Checker.inspectLegacy` (`pkg/yow/patch/legacy.go`)
field-for-field. The constant `u32@0x2C == 0x500001` and
`u32@4 == 1` that the parser requires are both present (see §3).

## 2. Full byte map — observed (every byte accounted for)

| Range (file offset) | Size | Content |
| --- | --- | --- |
| `0x00000` – `0x00028` | 40 | Header summary block (len, format, version, app offset/size/crc, radio offsets/sizes) |
| `0x00028` – `0x0002C` | 4 | Header-summary CRC-32 = `0x44a887b9` over bytes `[0x00:0x28]` ✓ |
| `0x0002C` – `0x00080` | 84 | Section-record table: magic `0x00500001` + 4 × 20-byte records |
| `0x00080` – `0x00084` | 4 | Record-table CRC-32 = `0xcfda7b3c` over bytes `[0x2C:0x80]` ✓ |
| `0x00084` – `0x71CF4` | 466 032 | **application** section payload (kind `0x100001`) |
| `0x71CF4` – `0xCAA11` | 363 805 | **wifi** section payload (kind `0x100002`) |
| `0xCAA11` – `0xCAA14` | 3 | alignment pad (included in wifi CRC, see §4) |
| `0xCAA14` – `0xCEE11` | 17 405 | **bluetooth** section payload (kind `0x100003`) |
| `0xCEE11` – `0xCEE14` | 3 | alignment pad (included in bluetooth CRC) |
| `0xCEE14` – `0xD2E14` | 16 384 | **bootloader** section payload (kind `0x100004`) |
| `0xD2E14` – `0xD2E18` | 4 | whole-file CRC-32 = `0x130a43fb` over bytes `[0x00:0xD2E14]` ✓ |

Total = `0xD2E18` = 863 768 bytes = `u32@0x00`. **No unaccounted bytes.**

## 3. Header fields — observed

Summary block (`0x00`–`0x28`):

| Off | Value | Meaning |
| --- | --- | --- |
| `0x00` | `0x000D2E18` | total image length = 863 768 (= file size) |
| `0x04` | `0x00000001` | container format tag (parser requires `== 1`) |
| `0x08` | `0x000005FB` | firmware version = **1531** |
| `0x0C` | `0x00000084` | application payload start |
| `0x10` | `0x00071C70` | application payload size (466 032) — mirror of record-0 size |
| `0x14` | `0xDCC5CBA1` | application CRC-32 — mirror of record-0 CRC |
| `0x18` | `0x00071CF4` | wifi start — mirror of record-1 start |
| `0x1C` | `0x00058D1D` | wifi size — mirror of record-1 size |
| `0x20` | `0x000CAA14` | bluetooth start — mirror of record-2 start |
| `0x24` | `0x000043FD` | bluetooth size — mirror of record-2 size |

(The parser re-checks these mirror fields at `legacy.go:85-91`.)

Section-record table (`0x2C`–`0x80`): magic `u32@0x2C = 0x00500001`, then four
20-byte records `{kind, start, size, crc32, detail}`:

| # | Name | kind | start | size | CRC-32 | detail |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | application | `0x100001` | `0x00084` | 466 032 | `0xDCC5CBA1` | 1531 (version) |
| 1 | wifi | `0x100002` | `0x71CF4` | 363 805 | `0x8DC2465E` | 0 |
| 2 | bluetooth | `0x100003` | `0xCAA14` | 17 405 | `0x24C1D05F` | 0 |
| 3 | bootloader | `0x100004` | `0xCEE14` | 16 384 | `0xE0B39460` | 4 (bl version) |

All eight `start`/`size`/`crc`/`detail` fields match `evidence/sections.json`.

> **Compact-legacy quirk check** (flagged in the task): no spurious 0-byte
> bootloader record exists here. The bootloader is a real 16 384-byte section
> (`detail = 4`). All four records have non-zero size and valid CRCs.

## 4. Checksum schemes — observed and verified

Three container-level CRC-32 words, all verified recomputed (standard
zlib/IEEE CRC-32, matching `patch.crc`):

- header-summary CRC `u32@0x28` over `[0x00:0x28]` → `0x44a887b9` ✓
- record-table CRC `u32@0x80` over `[0x2C:0x80]` → `0xcfda7b3c` ✓
- whole-file CRC `u32@(len-4)` over `[0x00:len-4]` → `0x130a43fb` ✓

Per-section CRC is computed over `data[start : next_section_start]` (last
section ends at `len-4`), i.e. **including the up-to-3 alignment pad bytes** —
exactly what `legacy.go:44` checks (`crc(data[start:end]) != r.crc`). Verified:

| Section | CRC over `[start:next]` | pad bytes folded in |
| --- | --- | --- |
| application | `0xDCC5CBA1` ✓ | 0 |
| wifi | `0x8DC2465E` ✓ | 3 |
| bluetooth | `0x24C1D05F` ✓ | 3 |
| bootloader | `0xE0B39460` ✓ | 0 |

This reproduces the `crc_matches_with_padding_bytes` field in
`sections.json` (`[0]`, `[3]`, `[3]`, `[0]`). The application (ends exactly on
the wifi boundary) and the bootloader (ends exactly at `len-4`) need no padding;
the two radio blobs each get 3 pad bytes to re-align the following section.

## 5. DexaFix parser cross-check — observed

`cd /workspaces/dexa-fix && go run ./tools/yowfirmware inspect --model WSM02 firmware-files/wsm02_1531_stock.bin`
prints **`yowfirmware: Unsupported scale model or recipe`** and exits 1.

Reason (from `tools/yowfirmware/main.go:103-104` + `pkg/yow/recipe`): `inspect`
first calls `set.Recipe("WSM02")`, and the embedded recipe set contains only
`WBS03` and `WBS06`. WSM02 is a **sleep mat, not a scale**, so it has no patch
recipe and `inspect` never reaches the container parser. This matches the
sibling `wsm02_6201_stock` note that WSM02 is a non-pinned baseline.

The container parser `inspectLegacy` was therefore validated **by hand against
its own source** (`pkg/yow/patch/legacy.go`), field-by-field: every structural
invariant the parser enforces (header `len`/`== 1`/`0x500001` magic, the three
container CRCs, four records with `kind == 0x100001+i`, `start >= 0x84`,
`start+size <= next`, per-section CRC with padding, `app.start == 0x84`,
`app.detail == version`, runtime-version word at `appEnd-4 == version`,
SP word `u32@0x84`, reset vector `u32@0x88`) holds for this image (see §3–§4
and `02-memory-and-boot.md`). Only the **model-specific** checks the parser adds
on top (`p.StackPointer`, `p.Resources` radio/bootloader baselines,
`p.Bootloader`, `p.FlashLimit`, `p.RuntimeVersion`) are not asserted, because no
WSM02 recipe supplies those baselines.

Note WSM02 **is** present in `pkg/withings/model/firmware.go:42` as a known
downloadable firmware (`Sleep Analyzer (WSM02)`, version 1531,
`https://cdnfw.withings.net/wsm02/wsm02_1531_fMvB9s.bin`) — it is a recognised
device, just not a patch target.

## 6. Firmware-version / sibling differences — observed

Compared with the batch-1 sibling `wsm02_6201_stock` (same container format):

| Field | 1531 (this image) | 6201 (sibling) |
| --- | --- | --- |
| header version `u32@8` / app `detail` | 1531 | 6201 |
| application size | 466 032 | 498 260 |
| bootloader `detail` (version) | **4** | 6 |
| wifi blob size / SHA-256 | 363 805 / `a85fe6…a309af` | 363 805 / `a85fe6…a309af` (**identical**) |
| bluetooth blob size / SHA-256 | 17 405 / `62eeee…348a64` | 35 769 / `652005…f36b74` (**different**) |

So the Wi-Fi co-processor blob is byte-identical across both WSM02 revisions
(and shared with `sct01_1401`, see `10-wifi-bluetooth-coprocessors.md`), while
the Bluetooth blob and the application differ between the two firmware versions.
