# Container format — `sct01_1401_stock.bin`

Status: **observed** unless marked otherwise. File:
`firmware-files/sct01_1401_stock.bin`, **813080 bytes**.

- SHA-256 of the whole file:
  `ae9a70277da808808795d0f35073d7c845a3857c68daf76d42db8ed7d1054a85`
  (the per-section SHA-256s are in `evidence/sections.json`).
- This is the **legacy four-section Withings container** (`0x500001` magic),
  the same layout DexaFix parses in `pkg/yow/patch/legacy.go` (`inspectLegacy`,
  `// yow:mirror bridge/src/yow_bridge/firmware/__init__.py#inspect`). Every byte
  of the file is accounted for by the header, the four section payloads (two with
  3 bytes of alignment padding), and the trailing whole-file CRC word.

## Header (bytes 0x00–0x83), little-endian `uint32`

All values **observed** by dumping the raw bytes (`od -A x -t x1`) and
cross-checked against `evidence/sections.json`.

| Offset | Field (per `inspectLegacy`) | Value (this image) | Meaning |
| --- | --- | --- | --- |
| 0x00 | `total_size` | `0xc6818` = 813080 | Whole-file size; equals `len(data)` (checked). |
| 0x04 | `format` | `1` | Fixed container format tag (checked == 1). |
| 0x08 | `version` | `0x579` = **1401** | Firmware version (decimal). |
| 0x0C | (app start, unlabelled) | `0x84` | Equals the application record's `start`. |
| 0x10 | `app_size` | `0x65670` = 415344 | Must equal application record's `size` (checked). |
| 0x14 | `app_crc` | `0xf2837aa1` | Must equal application record's `crc` (checked). |
| 0x18 | `wifi_start` | `0x656f4` | Must equal wifi record's `start` (checked). |
| 0x1C | `wifi_size` | `0x58d1d` = 363805 | Must equal wifi record's `size` (checked). |
| 0x20 | `bt_start` | `0xbe414` | Must equal bluetooth record's `start` (checked). |
| 0x24 | `bt_size` | `0x43fd` = 17405 | Must equal bluetooth record's `size` (checked). |
| 0x28 | `header_crc` | `0xccf7a4c8` | CRC-32 of bytes `[0x00,0x28)`. **Verified** (see below). |
| 0x2C | `magic` | `0x500001` | Fixed container-type magic `inspectLegacy` requires. |
| 0x30+20·i | 4 section records (i=0..3) | see next table | `kind,start,size,crc,detail`, 20 bytes each, at 0x30/0x44/0x58/0x6C. |
| 0x80 | `record_area_crc` | `0x23b0b705` | CRC-32 of bytes `[0x2C,0x80)` (magic + 4 records). **Verified**. |
| 0x84 | — | — | Start of the application section payload. |

## Section records (offset 0x30, 20 bytes each)

| # | kind | start | size | crc32 | detail | role (confirmed from evidence) |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | `0x100001` | `0x84` | 415344 | `0xf2837aa1` | `1401` (= version) | **application** — main-MCU firmware (ARMv7-M, Thermo app) |
| 1 | `0x100002` | `0x656f4` | 363805 | `0x8dc2465e` | `0` | **wifi** — Broadcom **BCM43430A1** WLAN co-processor firmware |
| 2 | `0x100003` | `0xbe414` | 17405 | `0x24c1d05f` | `0` | **bluetooth** — Broadcom **BCM4343A1** BT controller patch |
| 3 | `0x100004` | `0xc2814` | 16384 | `0x169fbdbc` | `10` (= bootloader version) | **bootloader** — 16 KiB internal-flash bootloader |

`kind` for record *i* equals `0x100001 + i` as `inspectLegacy` requires (the kinds
simply number the sections). Section roles are **confirmed** from the section
payloads' own strings (`strings.md`, `11-radio-coprocessors.md`,
`04-boot-and-update.md`), not merely from the provisional names.

## CRC scheme — independently verified

`inspectLegacy` uses one CRC-32 (`crc()`; standard zlib/ISO-HDLC CRC-32,
confirmed because Python `zlib.crc32` reproduces every stored word). Each
section's CRC covers `data[start:end]` where `end` is the **next record's
`start`** (or `len(data)-4` for the last) — i.e. it **includes the alignment
padding** between sections, not just the declared `size`:

| Range checked | Stored | Recomputed `crc(data[start:end])` | Match |
| --- | --- | --- | --- |
| header `[0x00,0x28)` | `0xccf7a4c8` | `0xccf7a4c8` | yes |
| records `[0x2C,0x80)` | `0x23b0b705` | `0x23b0b705` | yes |
| trailer `[0, n-4)` | `0x321d744a` | `0x321d744a` | yes |
| application `[0x84,0x656f4)` | `0xf2837aa1` | `0xf2837aa1` | yes (pad 0) |
| wifi `[0x656f4,0xbe414)` | `0x8dc2465e` | `0x8dc2465e` | yes (**pad 3**) |
| bluetooth `[0xbe414,0xc2814)` | `0x24c1d05f` | `0x24c1d05f` | yes (**pad 3**) |
| bootloader `[0xc2814,0xc6814)` | `0x169fbdbc` | `0x169fbdbc` | yes (pad 0) |

This matches `sections.json`'s `crc_matches_with_padding_bytes`: `[0]` for
application and bootloader (the CRC covers the payload verbatim) and `[3]` for
wifi and bluetooth. The reason is purely alignment: `wifi` (size 363805 ≡ 1 mod
4) and `bluetooth` (size 17405 ≡ 1 mod 4) are each followed by **3 zero/pad
bytes** so the next section starts 4-byte aligned, and the record CRC runs to the
next `start`. For reference, a naive whole-payload CRC `crc(data[start:start+size])`
gives `0xe1599550` (wifi) and `0x6a779517` (bluetooth) — which do **not** match
the stored words; the padded range is the one the code actually checks.

## Application identity bytes checked by the parser

- Reset-vector table at file offset `0x84` (application section offset 0):
  initial SP `data[0x84:0x88]` = `0x20010000`; reset vector `data[0x88:0x8C]` =
  `0x000172a5` (Thumb bit set → code address `0x172a4`). **Observed** from raw
  bytes; matches `evidence/application/003-inspect_firmware_vector_table.json`
  (`initial_stack_pointer 0x20010000`, `reset_code_address 0x172a4`).
- `inspectLegacy` additionally requires `data[0x88]&1 == 1` (Thumb), the version
  stamp `u32(data, appEnd-4) == version`, `u32(data,0x84) == StackPointer`
  (the recipe's expected SP), and `app.detail == version`. These checks pass
  structurally for this image; the recipe's `StackPointer` cannot be checked for
  SCT01 (no recipe — see below).

## Trailer and byte accounting

- File offset `len-4` = `0xc6814` holds `0x321d744a` = CRC-32 of `data[:len-4]`
  (outermost integrity check). **Verified**.
- Accounting (no gap, no unaccounted byte):
  - header `0x00–0x83` = 132 bytes
  - application `0x84–0x656f3` = 415344 bytes
  - wifi `0x656f4–0xbe413` = 363805 payload **+ 3 pad** = 363808
  - bluetooth `0xbe414–0xc2813` = 17405 payload **+ 3 pad** = 17408
  - bootloader `0xc2814–0xc6813` = 16384 bytes
  - trailer CRC `0xc6814–0xc6817` = 4 bytes
  - total = 132 + 415344 + 363808 + 17408 + 16384 + 4 = **813080** = `total_size`. ✓

## Cross-check against DexaFix's own parser

SCT01 is a **new model family**, not in DexaFix's recipe set. `yowfirmware`
supports only WBS02/03/04/05/05S/06/13 (`ls
pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/`), so the tool
refuses the image at `profileOf(c.Recipe.Model)` before any container parsing:

```text
$ go run ./tools/yowfirmware inspect --model SCT01 firmware-files/sct01_1401_stock.bin
yowfirmware: Unsupported scale model or recipe
exit status 1
```

Because no recipe exists, the recipe-specific checks in `inspectLegacy` —
`StackPointer`, `Resources[]` baseline (radio/bootloader size+version+SHA-256),
`FlashLimit`, `ExpansionAt`, `Bootloader` version, and the `known_stock`/
`known_release` classification — **cannot run** for this image. What is proven
here is the model-independent structure that `inspectLegacy` would also check:
the `0x500001` magic, all three container CRCs, and all four section CRCs over
`[start,next_start)`, every one of which **verifies** against the raw bytes
(table above). This was done directly with `zlib.crc32`, reproducing DexaFix's
`crc()` exactly (the polynomial/init/refin/refout are the standard CRC-32 that
`crc()` implements). So: the image is a **structurally valid legacy four-section
container** whose every checksum passes; DexaFix simply has no SCT01 profile to
classify it as stock/release.

## Open questions

- No SCT01 recipe exists, so the parser's `StackPointer`/`ExpansionAt`/
  `FlashLimit`/resource-baseline checks are untested for this model. (Adding a
  recipe is out of scope for this read-only analysis.)
- The 3-pad bytes between wifi/bluetooth and the next section are assumed zero
  padding; they are covered by the section CRC but their content was not dumped
  byte-for-byte here.
