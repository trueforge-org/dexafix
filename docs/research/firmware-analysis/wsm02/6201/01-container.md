# Container format

Source file: `firmware-files/wsm02_6201_stock.bin`, 914,360 bytes, SHA-256
`d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3` (file hash, computed locally;
see `README.md` for the independent sources that corroborate this same digest for the
publicly-known `wsm02_6201_ecJHuz.bin` stock image).

This is the same **legacy four-section container** format used by every other scale image already
reviewed in this repository (`WS30`, `WBS04`, `WBS05`, `WBS06`, `WBS13`, `WBS05S`), and matches
`pkg/yow/patch/legacy.go`'s `inspectLegacy` byte-for-byte (**observed** — every check in that
function was reproduced independently below from the raw bytes, not merely asserted).

## `tools/yowfirmware` cross-check

```text
$ go run ./tools/yowfirmware inspect --model WSM02 firmware-files/wsm02_6201_stock.bin
yowfirmware: Unsupported scale model or recipe
```

**Observed.** `WSM02` is not one of the models the tool's recipe/profile table knows
(`pkg/yow/patch/patch_test.go` lists the supported set as `WS30, WS50, WBS04, WBS05, WBS06, WBS13,
WBS05S`; `WSM02` is absent). `patch.Inspect` → `profileOf(model)` fails before any byte of the
image is read, exactly as the brief anticipated ("`tools/yowfirmware` may not know WSM02"). The
cross-check below was therefore done by hand against `pkg/yow/patch/legacy.go`'s own logic, not by
running the tool successfully.

## Header, byte-for-byte (offsets are file offsets; all words little-endian `uint32`)

| Offset | Field | Value | Check in `legacy.go` |
| --- | --- | --- | --- |
| `0x00` | File size | `0x000DF3B8` = 914,360 | must equal `len(data)` — **matches** |
| `0x04` | Container flag | `1` | must equal `1` — **matches** |
| `0x08` | Firmware version | `0x1839` = 6201 | must be in `(0, 0xFFFFFF]` — **matches**; also the folder's `wsm02_6201_stock` version and the `version` field in `evidence/sections.json` |
| `0x0C` | Application start (duplicate) | `0x84` | not separately checked by `legacy.go`, but consistent with record 0's `start` |
| `0x10` | Application size | `0x079A54` = 498,260 | must equal record 0's `size` — **matches** |
| `0x14` | Application CRC-32 | `0x47333D53` | must equal record 0's `crc` — **matches** |
| `0x18` | Wi-Fi section start | `0x079AD8` | must equal record 1's `start` — **matches** |
| `0x1C` | Wi-Fi section size | `0x058D1D` = 363,805 | must equal record 1's `size` — **matches** |
| `0x20` | Bluetooth section start | `0x0D27F8` | must equal record 2's `start` — **matches** |
| `0x24` | Bluetooth section size | `0x8BB9` = 35,769 | must equal record 2's `size` — **matches** |
| `0x28` | CRC-32 of bytes `[0x00, 0x28)` | `0x0A0683BA` | `crc32.ChecksumIEEE(data[:0x28])` — **recomputed, matches** |
| `0x2C` | Container magic | `0x00500001` | must equal `0x500001` — **matches** |
| `0x30`–`0x7F` | Four 20-byte section records (below) | — | — |
| `0x80` | CRC-32 of bytes `[0x2C, 0x80)` (the magic word + all four records) | `0xEE0E8EF8` | `crc32.ChecksumIEEE(data[0x2C:0x80])` — **recomputed, matches** |
| `0x84` | Application section start = first word of the app's own Cortex-M vector table (initial SP) | `0x20010000` | must equal `p.StackPointer` (the recipe's expected app stack pointer) — consistent with every other legacy device reviewed |
| `0x88` | Application reset vector (Thumb bit set) | `0xDE9D` → target `0xDE9C` | odd (Thumb) bit required, target `>= 0x4000` and `< app.size + 0x4000` — **matches** |
| `0x8C` | NMI handler (second vector table entry, address `0x4008`) | `0xDF1D` | not separately checked, but consistent with a normal Cortex-M vector table continuing past Reset |
| `0x[DF3B4]` (= `n-4`) | Whole-file trailer CRC-32 of bytes `[0, n-4)` | `0x31CD1674` | `crc32.ChecksumIEEE(data[:n-4])` — **recomputed, matches** |

Every multi-byte field above was independently recomputed in Python (`zlib.crc32`, little-endian
`struct.unpack`) against the raw file and matched the stored value; this is not merely reading
`sections.json` back.

## The four section records (at `0x30 + 20*i`, each `kind, start, size, crc, detail` as `uint32`)

| # | `kind` | `start` | `size` (bytes) | `crc32` | `detail` (version) | Matches `evidence/sections.json`? |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | `0x100001` (application) | `0x84` | 498,260 | `0x47333D53` | 6201 | yes |
| 1 | `0x100002` (wifi) | `0x79AD8` | 363,805 | `0x8DC2465E` | 0 | yes |
| 2 | `0x100003` (bluetooth) | `0xD27F8` | 35,769 | `0x37E5FFFE` | 0 | yes |
| 3 | `0x100004` (bootloader) | `0xDB3B4` | 16,384 | `0x9F1656E3` | 6 (bootloader version) | yes |

`legacy.go`'s per-record check requires `kind == 0x100001 + i` and recomputes
`crc32.ChecksumIEEE(data[start:end])` where `end` is the **next record's start** (or `n-4` for the
last record), not `start+size` — this is why `crc_matches_with_padding_bytes` in `sections.json` is
non-zero for the `wifi` and `bluetooth` records (3 bytes each) but zero for `application` and
`bootloader`. Recomputed independently and **matches** for all four records:

| Record | `start`–`end` used for CRC | Declared `size` | Actual range length | Padding bytes | CRC match |
| --- | --- | --- | --- | --- | --- |
| application | `0x84`–`0x79AD8` | 498,260 | 498,260 | 0 | yes |
| wifi | `0x79AD8`–`0xD27F8` | 363,805 | 363,808 | 3 | yes |
| bluetooth | `0xD27F8`–`0xDB3B4` | 35,769 | 35,772 | 3 | yes |
| bootloader | `0xDB3B4`–`0xDF3B4` (`n-4`) | 16,384 | 16,384 | 0 | yes |

This reproduces `legacy.go`'s exact per-record CRC window (next-record-start, not
declared-size) and confirms the three padding bytes trailing the `wifi` and `bluetooth` blobs are
included in their checksummed range, exactly as `sections.json`'s
`crc_matches_with_padding_bytes` flags already indicated.

## Byte accounting (every byte of the 914,360-byte file)

| Range | Length | Content |
| --- | --- | --- |
| `0x000`–`0x02F` | 48 | Header fields (file size, flag, version, app start/size/crc, radio start/size duplicates, header CRC, magic) |
| `0x030`–`0x07F` | 80 | Four 20-byte section records |
| `0x080`–`0x083` | 4 | CRC-32 of the magic + records (`0x2C`–`0x80`) |
| `0x084`–`0x79AD7` | 498,260 | **Application** section (= Cortex-M image, vector table at its own offset 0) |
| `0x79AD8`–`0xD27F7` | 363,808 (363,805 + 3 padding) | **Wi-Fi** section (Broadcom radio-chip blob; see `09-wifi-bluetooth-coprocessors.md`) |
| `0xD27F8`–`0xDB3B3` | 35,772 (35,769 + 3 padding) | **Bluetooth** section (Broadcom radio-chip blob) |
| `0xDB3B4`–`0xDF3B3` | 16,384 | **Bootloader** section (own 20-byte record `detail`/version `6` at its last 4 bytes) |
| `0xDF3B4`–`0xDF3B7` | 4 | Whole-file trailer CRC-32 |

Total: 48 + 80 + 4 + 498,260 + 363,808 + 35,772 + 16,384 + 4 = 914,360 bytes = the full file. Every
byte is accounted for; none is unexplained padding beyond the three 3-byte CRC-inclusion gaps noted
above (which themselves sit inside the `wifi`/`bluetooth` ranges, not outside them).

## Observed vs inferred

- **Observed**: every header field, every section record, every CRC-32 (header, record-table, four
  section, whole-file trailer) recomputed and matched by hand against the raw bytes. The container
  format is identical to `legacy.go`'s model for `WS30`/`WBS04`/etc.
- **Observed**: `WSM02` is absent from `tools/yowfirmware`'s own supported-model list, so the tool
  itself cannot inspect this image; this page's cross-check is therefore against the parser's
  *logic*, read from source, not against a successful tool run.
- **Inferred**: the section *names* `application`/`wifi`/`bluetooth`/`bootloader` are the
  provisional labels the brief asks to confirm per-section from evidence, not something this
  container format states; `02`–`09` confirm each role from content (strings, vector tables, radio
  firmware byte-identity with `WBS04`).
