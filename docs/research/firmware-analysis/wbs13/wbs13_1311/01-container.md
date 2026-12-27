# 01 — Container format and integrity (WBS13 stock 1311)

Model code **WBS13** (Withings Body Smart). Whole image
`firmware-files/wbs13_1311_stock.bin`, **1,213,984 bytes**
(`0x128620`), SHA-256
`e9a98ceb50f18b5dc2e439296b6133fec9f33ae5362785763da232b9e92b6217`.

All offsets below are **observed** from the raw bytes and cross-checked against
`evidence/sections.json` and DexaFix's own parser (`pkg/yow/patch/wbs13.go`,
run through `tools/yowfirmware`). Every integrity word was recomputed here with
the standard zlib CRC-32.

## Container shape — a TLV header (magic `01 00 50 00`)

WBS13 uses a type-length-value container, not the legacy fixed-offset one of the
older models. The layout matches `docs/developer/23-yow-firmware-discovery.md`
§3.2 exactly.

- **Header, bytes `0x00..0x54` (84 bytes), CRC-32 at `0x54` (offset 84).**
  - `u16 @0 = 1` — container version/magic low word (observed `01 00`).
  - `u16 @2 = 80` (`0x50`) — header/record-table length marker (observed
    `50 00`); together the first four bytes read `01 00 50 00`, the "magic".
  - Bytes `0x04..0x54`: four 20-byte section records (below).
  - `u32 @84` = `0xd0168de2` = `CRC-32(bytes[0:84])`. **Verified** (stored ==
    computed).
- **Section payloads** begin at `0x58` (offset 88) and are laid end to end with
  no padding and no trailing bytes.

Each section record is `<kind:u16, length:u16, start:u32, size:u32, crc32:u32,
version:u32>` with a fixed `length = 16`. The parser requires `start` to equal
the running payload offset, `size != 0`, `size % 4 == 0`, `start+size <= file`,
and `CRC-32(payload) == crc32`.

## The four sections — every byte accounted for

| # | Record off | Kind | Name (confirmed) | start | size | version word | CRC-32 (stored = computed) |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | `0x04` | `1` | application | `0x58` (88) | 665,680 (`0xA2850`) | 1311 | `0x5b40b042` ✓ |
| 2 | `0x18` | `4` | bootloader | `0xA28A8` (665,768) | 32,768 (`0x8000`) | 2 | `0x227fb5e4` ✓ |
| 3 | `0x2C` | `12` (`0xC`) | wireless (STM32 radio stack) | `0xAA8A8` (698,536) | 78,052 (`0x130E4`) | `17694977` = `0x010E0E01` | `0xbde7c6d0` ✓ |
| 4 | `0x40` | `13` (`0xD`) | wifi (WLAN chip firmware) | `0xBD98C` (776,588) | 437,396 (`0x6AC94`) | 0 | `0x2abeec19` ✓ |

Accounting: `88 (header) + 665,680 + 32,768 + 78,052 + 437,396 = 1,213,984` =
exact file length. **No trailing bytes, no gaps, no padding.** The
`crc_matches_with_padding_bytes: [0]` in `sections.json` means each CRC matches
the exact section bytes with zero padding (for the wifi section the central run
also records matches with 1–3 padding bytes, an artefact of its 4-byte
alignment; the zero-padding match is the real one).

### What each `version` word means (observed / inferred)

- **application `1311`** — the firmware version (observed). The same value is
  stored twice *inside* the application payload: at the record's `version`
  field, at `runtimeVersionOffset`, and as the last word of the application
  (`u32 @ appStart+appSize-4`); the WBS13 parser checks all three agree
  (`pkg/yow/patch/wbs13.go` lines 42–51). Strings `[WBS13] Firmware version =
  %d` and `%cappliver=%d&appname=WBS13&apppfm=device` confirm `1311` as the
  app/API version.
- **bootloader `2`** — the Withings bootloader version (string `[Withings]
  Bootloader version : %d`; parser compares the last word of the bootloader
  section to the recipe's pinned `2`).
- **wireless `0x010E0E01`** — packed STM32 wireless-coprocessor stack version;
  bytes `01 0E 0E 01`. Strings `Wireless Firmware version %d.%d.%d`, `Wireless
  Firmware type 0x%02x`, `FUS version %d.%d.%d` suggest type `0x01`, version
  `14.14.1` (**inferred** decomposition; the exact field split is **unknown**).
- **wifi `0`** — no version word; the WLAN blob carries its own banner string
  (`7.45.96_TOB`, below) instead. Its `version` record field is 0.

## Cross-check with DexaFix's parser

`go run ./tools/yowfirmware inspect --model WBS13
firmware-files/wbs13_1311_stock.bin` (read-only) returns:

```json
{ "model": "WBS13", "version": 1311, "size": 1213984,
  "sha256": "e9a98ceb50f18b5dc2e439296b6133fec9f33ae5362785763da232b9e92b6217",
  "bootloader": 2, "classification": "known_stock" }
```

So DexaFix classifies this exact image as a **known stock** WBS13 1311 image
(it equals a recipe's `SourceSHA256`), and every field the parser validates
(header magic, header CRC, the four records' kinds/offsets/sizes/CRCs, the
application stack pointer and reset vector, the triple-stored version word)
passes against the real bytes. The parser additionally pins the bootloader,
wireless and wifi sections to the model baseline by size, version and SHA-256;
those SHA-256 values are the per-section hashes in `evidence/sections.json`.

## Integrity model (what a patch may not break)

Three CRC words protect the container: the **header CRC** (`@84`, over
`[0:84]`) and one **per-section CRC** (each over its own payload). There is no
whole-file CRC in the WBS13 container (unlike the legacy container, which has a
trailing whole-file CRC). Any change to a section payload must recompute that
section's CRC; any change to a record (or the header) must recompute the header
CRC. The application additionally self-describes its version in three places
that must stay equal. This matches the "what a patch may never touch" map in
`docs/developer/23-yow-firmware-discovery.md` §3.4.
