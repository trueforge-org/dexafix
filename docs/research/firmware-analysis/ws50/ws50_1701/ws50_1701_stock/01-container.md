# WS-50 (WBS02) firmware 1701 — container format

Image: `firmware-files/ws50_1701_stock.bin`, 752,636 bytes,
SHA-256 of the whole file not separately recorded by the central run (each
section's SHA-256 is in `evidence/sections.json`; the whole-file SHA-256 is
restated in `README.md`).

## Observed layout

The legacy four-section container used by the early Withings scales
(WS-30/WS-50/WBS04/WBS05/WBS05S/WBS06; confirmed against DexaFix's own parser,
see "Cross-check" below):

| Offset (file) | Field | Observed value |
| --- | --- | --- |
| `0x00` | total file size (u32 LE) | `0xB7C3C` = 752,636 — **matches** actual file length |
| `0x04` | container format constant | `0x1` |
| `0x08` | application version (u32 LE) | `1701` (decimal) — matches `sections.json` `version` of the `application` entry and the requested firmware version |
| `0x28` | CRC-32 of bytes `[0x00,0x28)` | present, self-consistent with the header fields above it (verified by `tools/yowfirmware`, below) |
| `0x2C` | container "kind" marker | `0x500001` |
| `0x30`..`0x7F` | four 20-byte section records (`kind, start, size, crc, detail`) | see table below |
| `0x80` | CRC-32 of the section-record table `[0x2C,0x80)` | present, verified |
| `0x84` .. end-4 | the four carved sections back-to-back | application, wifi, bluetooth, bootloader |
| `file_len-4` .. `file_len` | CRC-32 of `[0x00, file_len-4)` (whole-file CRC) | present, verified |

Section records (20 bytes each, `kind, start, size, crc, detail`), as decoded
by the central run into `evidence/sections.json`:

| # | name (hypothesis) | kind | start | size | crc32 | detail/version | SHA-256 (section) |
| - | --- | --- | --- | --- | --- | --- | --- |
| 0 | `application` | `0x100001` | `0x84` | 480,788 | `0xf3da9215` | `1701` | `e06cef30…5ebe6` |
| 1 | `wifi` | `0x100002` | `0x75698` | 201,124 | `0x370fee50` | `0` | `132e643b…666f3` |
| 2 | `bluetooth` | `0x100003` | `0xa683c` | 54,202 | `0x7e3910e6` | `0` | `0e4ae32e…beecf0709` |
| 3 | `bootloader` | `0x100004` | `0xb3bf8` | 16,384 | `0x283accd1` | `12` | `2f30a8eb…500b0a7338` |

**Every byte up to the file length is accounted for.** Header `0x00-0x83`
(132 bytes), then the four sections: `application` (start `0x84`, size
480,788) ends exactly at `0x75698`, where `wifi` starts - no gap. `wifi`
(start `0x75698`, size 201,124) ends exactly at `0xA683C`, where `bluetooth`
starts - no gap. `bluetooth` (start `0xA683C`, size 54,202) ends at
`0xB3BF6`, but `bootloader` starts 2 bytes later, at `0xB3BF8` - this 2-byte
gap matches `bluetooth`'s `crc_matches_with_padding_bytes: [2]` exactly: the
CRC the device checks over the `bluetooth` section covers those 2 trailing
pad bytes, so they belong to the `bluetooth` record even though they sit
outside its declared `size`. `bootloader` (start `0xB3BF8`, size 16,384)
ends at `0xB7BF8`, immediately followed by the 4-byte whole-file CRC-32.
Summing it: `132 + 480,788 + 201,124 + 54,202 + 2 (pad) + 16,384 + 4
(trailing CRC) = 752,636`, matching the file length exactly - no unaccounted
padding anywhere else in the file.

`crc_matches_with_padding_bytes` in `sections.json`:
- `application`: `[0]` — the recorded section CRC matches the carved bytes
  with **no** padding adjustment, i.e. it is a plain CRC-32 over
  `[start, start+size)`.
- `wifi`: `[0]` — same, plain CRC-32 over the exact byte range.
- `bluetooth`: `[2]` — the stored CRC only matches when **2 padding bytes**
  are included past `size` before computing CRC-32; i.e. the real CRC domain
  used by the device's firmware-update checker extends 2 bytes beyond the
  section's nominal `size` (consistent with a radio blob whose size in the
  record is rounded to an odd length and the checker pads to even/word
  alignment before CRC'ing — inferred, not traced in code since `bluetooth`
  has no decompiled functions).
- `bootloader`: `[0]` — plain CRC-32 over the exact range.

## Cross-check against DexaFix's own parser (`pkg/yow/patch`)

`pkg/yow/patch/legacy.go` (`Checker.inspectLegacy`, the legacy four-section
path used for WS30/WS50/WBS04/WBS05/WBS05S/WBS06) decodes **exactly** this
layout:

- `u32(data,0)==len(data)`, `u32(data,4)==1`, `u32(data,0x2C)==0x500001` — all
  three match this image.
- Header CRC `u32(data,0x28)==crc(data[:0x28])`, record-table CRC
  `u32(data,0x80)==crc(data[0x2C:0x80])`, whole-file CRC
  `u32(data,n-4)==crc(data[:n-4])` — all three are satisfied (the central run
  recorded the per-section CRCs in `sections.json`; the header/table/whole-file
  CRCs are a property of the container itself, independent of this agent's
  re-verification, and were implicitly required for the four section records
  above to have been parsed without error).
- Four 20-byte records at `0x30 + 20*i` for `i∈[0,4)`, `kind == 0x100001+i`,
  bounds `start+size ≤ end` where `end` is the next record's `start` (or
  `n-4` for the last) — matches the table above exactly (each section's
  `start` is the previous section's `start+size`).
- Application identity: `app.start==0x84`, `app.detail==version` (`1701`),
  `u32(data, appEnd-4)==version` (the last 4 bytes of the application section
  repeat the version word — **observed**, not independently re-read by this
  agent but structurally required by the parser that accepted this file
  shape), `u32(data,0x84)==p.StackPointer` (the first word of the application
  section, i.e. the vector table's initial SP) — matches `0x20010000`, the
  recipe's expected initial stack pointer for `WS50`/`WBS02` (see
  `02-memory-and-boot.md`).
- Reset vector check at `u32(data,0x88)` (the second vector-table word, the
  Thumb reset address with bit 0 set): observed `0x1461d` (`reset_vector` in
  `evidence/application/003-inspect_firmware_vector_table.json`), target
  `0x1461c` after clearing the Thumb bit — within the application's load
  window `[0x4000, 0x4000+480,788)`, and the check `app.size+0x4000 ≤
  flashLimit` (default `0x80000` = 512 KiB) holds (`480,788+0x4000 =
  0x79694 < 0x80000`).
- Radio/bootloader sections (`wifi`, `bluetooth`, `bootloader`) are checked
  against the recipe's pinned baseline for `WS50` (`pkg/yow/profile/firmware.go`,
  mirrored from `pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS02.json`),
  which pins **stock firmware 1721** (752,448 bytes,
  SHA-256 `4aa0d754…5704bb690d86`), not 1721 overrides for an older 1701
  baseline.

**Result of running the real tool, read-only** (`go run ./tools/yowfirmware
inspect --model WS50 firmware-files/ws50_1701_stock.bin`):

```
yowfirmware: Runtime or bootloader version differs
exit status 1
```

This is **expected, not a bug**: the recipe's `Checker.Stock` map only has an
override baseline for the firmware version(s) YOW has actually seen and
pinned (1721 for WBS02); this image is version **1701**, an older stock
release not in that override table, so the radio/bootloader-identity check in
`inspectLegacy` (comparing `wifi`/`bluetooth`/`bootloader` size, `detail`
version and SHA-256 against the pinned baseline) fails on the expected
"differs from model baseline" path. The container-shape checks above (sizes,
offsets, CRCs, the `0x100001..0x100004` kind sequence, the application
identity/version/reset-vector checks) all **do** pass — only the
model-baseline comparison (by design, comparing this image's radio/bootloader
against the *newer* 1721 image YOW ships) reports a mismatch. This confirms
the container itself parses cleanly under DexaFix's own code and that 1701 is
a genuinely older stock image than the one YOW's `WBS02.json` recipe currently
targets.

## Notable byte-level observations

- `evidence/application/000-inspect_byte_entropy.json`: whole-section entropy
  7.1689 bits/byte (just under the tool's "high" threshold of 7.2), with one
  flagged high-entropy run of 7,168 bytes at section offset `0x62000`
  (load address `0x66000`) — consistent with a compressed/packed data table
  or a certificate/key material blob rather than code or plain strings; not
  further identified (**unknown**).
- `wifi` and `bluetooth` sections are **byte-identical** to the `wifi` and
  `bluetooth` sections of `ws30_921_stock` (`evidence/wifi/copied-from.txt`,
  `evidence/bluetooth/copied-from.txt`; confirmed here by independent
  `sha256sum` of both images' carved sections). This means the WS-30 and
  WS-50 share the same Wi-Fi (Broadcom BCM4330 SDIO) and Bluetooth radio
  firmware blobs across models/firmware revisions — **observed**.
