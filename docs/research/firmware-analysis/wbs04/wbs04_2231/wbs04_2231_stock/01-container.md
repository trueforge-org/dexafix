# Container format — `wbs04_2231_stock.bin`

Status: **observed** unless marked otherwise. File: `firmware-files/wbs04_2231_stock.bin`,
973212 bytes, SHA-256 `9668a637640bc031019148a8259c1f740d1517cc61eabbf66a88c549c97d58e1`.

This is the legacy four-section Withings scale container (`pkg/yow/patch/legacy.go`,
`inspectLegacy`, mirrors `bridge/src/yow_bridge/firmware/__init__.py#inspect`). Every byte of
the file is accounted for by the header, the four section payloads, and the trailing whole-file
CRC word; there is no unaccounted padding.

## Header (bytes 0x00–0x83), all little-endian `uint32`

| Offset | Field | Value (this image) | Meaning |
| --- | --- | --- | --- |
| 0x00 | `total_size` | `0xed99c` = 973212 | Whole-file size; equals `len(data)`. |
| 0x04 | `format` | `1` | Fixed container format tag. |
| 0x08 | `version` | `2231` | Firmware version (decimal), also stamped at the end of the application section and (per recipe) at the "expansion"/runtime-version slot. |
| 0x0C | (unlabelled) | `0x84` | Equal to the application section's `start`; not independently checked by `inspectLegacy`, but consistent with it. |
| 0x10 | `app_size` | `557112` | Must equal application record's `size` (checked). |
| 0x14 | `app_crc` | `0x6599d55b` | Must equal application record's `crc` (checked). |
| 0x18 | `wifi_start` | `0x880bc` | Must equal wifi record's `start` (checked). |
| 0x1C | `wifi_size` | `363805` | Must equal wifi record's `size` (checked). |
| 0x20 | `bt_start` | `0xe0ddc` | Must equal bluetooth record's `start` (checked). |
| 0x24 | `bt_size` | `35769` | Must equal bluetooth record's `size` (checked). |
| 0x28 | `header_crc` | `0xcd60f1b3` | CRC-32 of bytes `[0x00,0x28)` — the fields above, not including itself. |
| 0x2C | `magic` | `0x500001` | Fixed container-type magic that `inspectLegacy` requires. |
| 0x30+20·i | 4 section records (i=0..3) | see table below | `kind, start, size, crc, detail` (5×`uint32` = 20 bytes each), `i`=0..3 at 0x30, 0x44, 0x58, 0x6C. |
| 0x80 | `record_area_crc` | `0x842b4eb0` | CRC-32 of bytes `[0x2C,0x80)` — the magic word + all four records. |
| 0x84 | — | — | Start of the application section payload (see below). |

The exact CRC-32 variant and the ranges it is taken over come from `inspectLegacy`, confirmed
against the raw bytes above (computed values match without needing to guess the polynomial —
DexaFix's own `crc()` helper is what `go run ./tools/yowfirmware inspect` uses and it accepted
this file as `known_stock`).

## Section records (offset 0x30, 20 bytes each)

| # | kind | start | size | crc32 | detail | role (confirmed) |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | `0x100001` | `0x84` | 557112 | `0x6599d55b` | `2231` (= firmware version) | **application** — main MCU firmware |
| 1 | `0x100002` | `0x880bc` | 363805 | `0x8dc2465e` | `0` | **wifi** — Broadcom Wi-Fi/combo co-processor firmware |
| 2 | `0x100003` | `0xe0ddc` | 35769 | `0x37e5fffe` | `0` | **bluetooth** — Broadcom BCM4343A1 BT co-processor firmware |
| 3 | `0x100004` | `0xe9998` | 16384 | `0xd307eb53` | `12` (= bootloader version) | **bootloader** — second-stage internal-flash bootloader |

`kind` for record *i* is required by `inspectLegacy` to equal `0x100001 + i`, i.e. the kind values
simply number the sections; they are not independent type IDs chosen per-model. Each record's
`crc` is a CRC-32 of exactly `data[start:end]` where `end` is the next record's `start` (or,
for the last record, `len(data)-4`) — i.e. **whole-section CRC-32, no padding bytes excluded**.
This matches `sections.json`'s `crc_matches_with_padding_bytes: [0]` for `application` and
`bootloader` (crc covers the section verbatim) — the tool reports padding bytes `[3]` for `wifi`
and `bluetooth` only because those two sections' *file lengths* are not 4-byte aligned (363805
and 35769 are both ≡ 1 mod 4) and the carving/alignment bookkeeping records that, not because the
CRC itself skips bytes; the CRC range used by `inspectLegacy` is still `[start, next_start)`
exactly.

The application section additionally carries:

- Its own version stamp at the **last 4 bytes of the section** (`data[appEnd-4:appEnd]` =
  `0x1a97/0x1a98` region near end of section) equal to `version` (2231) — **observed** via the
  parser's check `u32(data, appEnd-4) != version`; not independently re-verified against raw bytes
  here (the parser already enforces it and the tool reported `known_stock`).
- Its reset vector at file offset `0x88` = `0x1a9e5` (Thumb bit set → code address `0x1a9e4`),
  which is the second slot of the application's own ARMv7-M vector table at file offset `0x84`
  (initial SP `data[0x84:0x88]` = `0x20010000`, matches `evidence/application/003-...json`
  `initial_stack_pointer`).

## Trailer

- File offset `len(data)-4` = `0xed998` holds `0xbfe43b35`: CRC-32 of the **entire file except
  this last word**, i.e. `data[:len(data)-4]`. This is the outermost integrity check.
- Byte accounting: header `0x00–0x83` (132 bytes) + application `0x84–0x880bb` (557112 bytes) +
  wifi `0x880bc–0xe0ddb` (363805 bytes) + bluetooth `0xe0ddc–0xe9997` (35769 bytes) + bootloader
  `0xe9998–0xed997` (16384 bytes) + trailer CRC `0xed998–0xed99b` (4 bytes) = `0xed99c` =
  973212 bytes = exactly `total_size`. No gap, no unaccounted byte.

## Cross-check against DexaFix's own parser

```
$ go run ./tools/yowfirmware inspect --model WBS04 firmware-files/wbs04_2231_stock.bin
{
  "model": "WBS04", "version": 2231, "size": 973212,
  "sha256": "9668a637640bc031019148a8259c1f740d1517cc61eabbf66a88c549c97d58e1",
  "bootloader": 12, "classification": "known_stock"
}
```

`known_stock` means `inspectLegacy` passed every check above *and* matched this exact SHA-256
against `pkg/yow/profile/firmware.go`'s pinned `pinWBS04.Stock` record (version 2231, size
973212, the same SHA-256) — i.e. this is byte-identical to the recipe's pinned stock WBS04 image,
which the recipe itself got from `http://cdnfw.withings.net/wbs04/wbs04_2231_1xHtQN.bin`
(**observed** from `pkg/yow/profile/firmware.go`, not re-downloaded here).

The `WBS04.json` recipe (`pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS04.json`)
additionally records `flashLimit: 1048576` (1 MiB internal flash budget for the application) and
`expansionAt: 557244` (= `0x880bc` − `0x4000` + ... i.e. the byte right after the application
section once rebased to its load address 0x4000; this is the YOW-only "expansion" area the patch
inserts after the stock application, not present as a section in the stock image above) and
`hostLimit: 48` (byte budget the stock firmware allows for the backend host name it is pinned to —
relevant to the Withings/owner protocol discussion in `05-network-protocol.md`).

## Open questions

- The exact CRC-32 polynomial/init/refin/refout used by `crc()` is defined in DexaFix's own code,
  not independently re-derived here from first principles; it is trusted because
  `yowfirmware inspect` (which calls the same `inspectLegacy`/`crc` code) validated the file.
