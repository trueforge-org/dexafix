# Container format — `wbs06_1181_stock.bin`

Status: **observed** unless marked otherwise. File: `firmware-files/wbs06_1181_stock.bin`,
897172 bytes, SHA-256 `3502d5fd5ac1f06bbba144bd74db8576f5a0da4cb92de6323875e67c990b01e3`.

This is the legacy four-section Withings scale container (`pkg/yow/patch/legacy.go`,
`inspectLegacy`, mirrors `bridge/src/yow_bridge/firmware/__init__.py#inspect`) — the same format
documented for `wbs04_2231_stock` in that image's `01-container.md`. Every byte of the file is
accounted for by the header, the four section payloads, and the trailing whole-file CRC word;
there is no unaccounted padding.

## Header (bytes 0x00–0x83), all little-endian `uint32`

Read directly from the raw file (`python3` struct-unpack against `wbs06_1181_stock.bin`):

| Offset | Field | Value (this image) | Meaning |
| --- | --- | --- | --- |
| 0x00 | `total_size` | `0xdb094` = 897172 | Whole-file size; equals `len(data)`. |
| 0x04 | `format` | `1` | Fixed container format tag. |
| 0x08 | `version` | `1181` | Firmware version (decimal), also stamped at the end of the application section. |
| 0x0C | (unlabelled) | `0x84` | Equal to the application section's `start`. |
| 0x10 | `app_size` | `481072` (`0x75730`) | Must equal application record's `size` (checked). |
| 0x14 | `app_crc` | `0x25917ff0` | Must equal application record's `crc` (checked). |
| 0x18 | `wifi_start` | `0x757b4` | Must equal wifi record's `start` (checked). |
| 0x1C | `wifi_size` | `363805` (`0x58d1d`) | Must equal wifi record's `size` (checked). |
| 0x20 | `bt_start` | `0xce4d4` | Must equal bluetooth record's `start` (checked). |
| 0x24 | `bt_size` | `35769` (`0x8bb9`) | Must equal bluetooth record's `size` (checked). |
| 0x28 | `header_crc` | CRC-32 of bytes `[0x00,0x28)` | Checked by `inspectLegacy` (`u32(data,0x28) == crc(data[:0x28])`). |
| 0x2C | `magic` | `0x500001` | Fixed container-type magic that `inspectLegacy` requires. |
| 0x30+20·i | 4 section records (i=0..3) | see table below | `kind, start, size, crc, detail` (5×`uint32` = 20 bytes each), `i`=0..3 at 0x30, 0x44, 0x58, 0x6C. |
| 0x80 | `record_area_crc` | CRC-32 of bytes `[0x2C,0x80)` | Checked (`u32(data,0x80) == crc(data[0x2C:0x80])`). |
| 0x84 | — | — | Start of the application section payload (see below). |

All of the above was independently reproduced byte-for-byte against the raw file in this review
(not merely trusted from `sections.json`): the header word at `0x00` little-endian decodes to
`897172`, matching `len(data)`; the four duplicate fields at `0x10`/`0x14`/`0x18`/`0x1c`/`0x20`/
`0x24` match the corresponding section record fields exactly (see next table); the magic at `0x2C`
is `0x500001`, the exact value `inspectLegacy` requires.

## Section records (offset 0x30, 20 bytes each: `kind, start, size, crc, detail`)

| # | kind | start | size | crc32 | detail | role (confirmed) |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | `0x100001` | `0x84` | 481072 | `0x25917ff0` | `1181` (= firmware version) | **application** — main MCU firmware |
| 1 | `0x100002` | `0x757b4` | 363805 | `0x8dc2465e` | `0` | **wifi** — Broadcom Wi-Fi/combo co-processor firmware |
| 2 | `0x100003` | `0xce4d4` | 35769 | `0x37e5fffe` | `0` | **bluetooth** — Broadcom BCM4343A1 BT co-processor firmware |
| 3 | `0x100004` | `0xd7090` | 16384 | `0xc1942187` | `4` (= bootloader version) | **bootloader** — second-stage internal-flash bootloader |

`kind` for record *i* is required by `inspectLegacy` to equal `0x100001 + i`; the kind values
simply number the sections, not independent per-model type IDs. Each record's `crc` is a
CRC-32 of exactly `data[start:end]` where `end` is the next record's `start` (or, for the last
record, `len(data)-4`) — whole-section CRC-32, no padding bytes excluded. This matches
`evidence/sections.json`'s `crc_matches_with_padding_bytes: [0]` for `application` and
`bootloader` (section length already 4-byte aligned) and `[3]` for `wifi` and `bluetooth` only
because those two sections' own byte lengths (363805, 35769) are each ≡ 1 mod 4 — the alignment
bookkeeping reports that padding, not a CRC that skips bytes; the CRC range `inspectLegacy` checks
is still exactly `[start, next_start)`.

The **wifi** and **bluetooth** sections are byte-identical (same SHA-256) to the `wifi`/`bluetooth`
sections already analysed in `wbs04_2231_stock` (see `evidence/wifi/copied-from.txt` and
`evidence/bluetooth/copied-from.txt`): the Withings scale line reuses the same Broadcom combo-chip
radio firmware blobs across models that share the same radio hardware. The **application** and
**bootloader** sections are model/version-specific and differ from `wbs04_2231_stock`'s.

The application section additionally carries, confirmed by direct byte read against the raw file:

- Its own version stamp at the **last 4 bytes of the section** (file offset `appEnd-4` =
  `0x757b0`): `struct.unpack('<I', data[0x757b0:0x757b4])` = `1181`, equal to `version`
  (**observed**, matches the parser's check `u32(data, appEnd-4) != version`).
- Its reset vector at file offset `0x88`: bytes `c1 75 01 00` little-endian = `0x000175c1`, i.e.
  reset handler `0x175c0` with the Thumb bit set — see `02-memory-and-boot.md`.
- Initial SP at file offset `0x84`: bytes `00 00 01 20` little-endian = `0x20010000`.

## Trailer

- File offset `len(data)-4` = `0xdb090` holds the CRC-32 of the **entire file except this last
  word** (`data[:len(data)-4]`), checked by `inspectLegacy`'s `u32(data, n-4) != crc(data[:n-4])`.
  This is the outermost integrity check; `go run ./tools/yowfirmware inspect` passing confirms this
  word is correct without needing to re-derive the exact CRC-32 variant from first principles here.
- Byte accounting: header `0x00–0x83` (132 bytes) + application `0x84–0x757b3` (481072 bytes) +
  wifi `0x757b4–0xce4d3` (363805 bytes) + bluetooth `0xce4d4–0xd708f` (35769 bytes) + bootloader
  `0xd7090–0xdb08f` (16384 bytes) + trailer CRC `0xdb090–0xdb093` (4 bytes) = `0xdb094` = 897172
  bytes = exactly `total_size`. No gap, no unaccounted byte.

## Cross-check against DexaFix's own parser

```
$ go run ./tools/yowfirmware inspect --model WBS06 firmware-files/wbs06_1181_stock.bin
{
  "model": "WBS06",
  "version": 1181,
  "size": 897172,
  "sha256": "3502d5fd5ac1f06bbba144bd74db8576f5a0da4cb92de6323875e67c990b01e3",
  "bootloader": 4,
  "classification": "known_stock"
}
```

`known_stock` means `inspectLegacy` passed every check above *and* matched this exact SHA-256
against `pkg/yow/profile/firmware.go`'s pinned `pinWBS06.Stock` record (version 1181, size 897172,
the same SHA-256) — i.e. this is byte-identical to the recipe's pinned stock WBS06 image, which the
recipe itself got from `http://cdnfw.withings.net/wbs06/wbs06_1181_XFUxfc.bin` (**observed** from
`pkg/yow/profile/firmware.go`, not re-downloaded here). `pkg/yow/profile/profile.go` additionally
confirms the model identity: `Name: "WBS06"`, `Label: "Body (WBS06)"`, `Transport: BLE`,
`Bootloader: 4` (matches the bootloader record's `detail` field exactly), and firmware version 1181
is listed first in `EnrolledFirmware`.

The `WBS06.json` recipe
(`pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS06.json`) additionally records:

- `expansionAt: 481204` (`0x757b4`) — exactly the wifi section's `start`, i.e. the byte right
  after the stock application once rebased to its load address `0x4000`; this is the YOW-only
  "expansion" area the patch appends after the stock application, not present as a section in the
  stock image analysed here.
- `expansionSize: 8192`, `outputSize: 905364` (patched image, 8192 bytes larger).
- No `flashLimit` field (absent/zero), so `inspectLegacy` uses its hard-coded
  `defaultFlashLimit = 0x80000` (512 KiB) — `legacy.go`'s own comment names this explicitly:
  *"The default internal-flash ceiling; WBS06 is a 512 KB part."* `app.size + 0x4000` = `481072 +
  16384` = `497456` (`0x79730`), under the 512 KiB (`0x80000`) ceiling, as required.
- `hostLimit: 48` (byte budget the stock firmware allows for the backend host name it is pinned
  to — relevant to the Withings/owner protocol discussion in `05-network-protocol.md`).
- `sourceCopies`/`writes` entries describing exactly which bytes the patch changes inside the
  stock application header region (offsets 0–~1300, all inside the application's own small
  resource/identity table near its start) — not analysed further here, as the brief is about the
  **stock** image, not the patch.

## Open questions

- The exact CRC-32 polynomial/init/refin/refout used by `crc()` is defined in DexaFix's own code,
  not independently re-derived here from first principles; it is trusted because
  `yowfirmware inspect` (which calls the same `inspectLegacy`/`crc` code) validated the file.
