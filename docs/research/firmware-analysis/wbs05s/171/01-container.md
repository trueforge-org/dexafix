# Container format — `wbs05s_171_stock.bin`

Status: **observed**, cross-checked against DexaFix's own parser and the live
tool. File: `firmware-files/wbs05s_171_stock.bin`, 983,600 bytes
(`0xF0230`), SHA-256
`70cba1120995f65ff2d2efb7a7b2aae397b759632fd16ec666403a1de917df2a`.

## Container kind

**Observed**: byte 0 is `01 00 60 00` little-endian = `0x00600001`, matching
the "tagged-section" container magic the brief names and the constant DexaFix
checks in `pkg/yow/patch/wbs05s.go` (`inspectWBS05S`, which itself mirrors
`bridge/src/yow_bridge/firmware/__init__.py#inspect_wbs05s`, per its
`yow:mirror` tag).

**Cross-check against DexaFix (observed, live run)**:

```console
$ go run ./tools/yowfirmware inspect --model WBS05S firmware-files/wbs05s_171_stock.bin
{
  "model": "WBS05S",
  "version": 171,
  "size": 983600,
  "sha256": "70cba1120995f65ff2d2efb7a7b2aae397b759632fd16ec666403a1de917df2a",
  "bootloader": 8,
  "classification": "known_stock"
}
```

`tools/yowfirmware` (`cmd: inspect --model M FILE`, `tools/yowfirmware/main.go`)
accepted the file for `--model WBS05S` directly — the brief's worry that the
tool "may not accept `--model WBS05S`" did not materialize; `WBS05S` is a
first-class case in `patch.Checker.Inspect` (`pkg/yow/patch/inspect.go`).
`classification: known_stock` means the whole-file SHA-256
(`70cba112…7df2a`) equals `pinWBS05S.Stock.SHA256` in
`pkg/yow/profile/firmware.go`, i.e. this is byte-for-byte the pinned stock
v171 release DexaFix already knows about (the same pin also records its
origin, `http://cdnfw.withings.net/wbs05s/wbs05s_171_jm1oTs.bin`).

## Header (offsets `0x00`–`0x67`, 104 bytes)

Parsed by hand from the raw bytes and against `inspectWBS05S`'s logic
(`for offset := 0x04; offset+4 <= 0x64; …`, 20-byte section records, one
16-byte end-marker record, then a CRC word at `0x64`):

| Offset | Bytes (LE) | Field | Value |
| --- | --- | --- | --- |
| `0x00` | `01 00 60 00` | magic / container kind | `0x00600001` |
| `0x04`–`0x17` (20 B) | — | section record: **app** | tag `0x100001`, start `0x68`, size `481728` (`0x759C0`), CRC32 `0x7a5357bf`, detail (version) `171` |
| `0x18`–`0x2b` (20 B) | — | section record: **bl** (bootloader) | tag `0x100004`, start `0x75a28`, size `16384` (`0x4000`), CRC32 `0x44830a96`, detail (version) `8` |
| `0x2c`–`0x3b` (16 B) | `0a 00 0c 00 f0 01 0f 00 40 00 00 00 01 00 00 00` | **end marker** (tag `0x000C000A`) | `end` field = `0xf01f0` |
| `0x3c`–`0x4f` (20 B) | — | section record: **wifi** | tag `0x10000D`, start `0x79a28`, size `437396` (`0x6ad14`), CRC32 `0x2abeec19`, detail (version) `0` |
| `0x50`–`0x63` (20 B) | — | section record: **bt** (Bluetooth radio firmware) | tag `0x10000E`, start `0xe46bc`, size `47924` (`0xbb34`), CRC32 `0x90ff630a`, detail (version) `0` |
| `0x64`–`0x67` | `8f 61 b5 ac` | header CRC | `0xacb5618f` |

The four section records are not laid out in container order (`app`, `bl`,
`end`, `wifi`, `bt`): the `app` and `bl` records come first, then the end
marker sits in the middle, then `wifi` and `bt`. The payload order on disk is
still `app → bl → wifi → bt → trailer`, matching the `start` offsets, not the
order of the 20-byte records in the header. `evidence/sections.json`
(produced centrally) lists the same four sections with the same `start`,
`size`, `crc32`, `version` and SHA-256 values — the central Ghidra run's
section map and this header-level parse agree exactly.

**Header CRC (observed)**: `inspectWBS05S` checks
`u32(data,0x64) == crc(data[:0x64])` where `crc` is
`crc32.ChecksumIEEE` (standard CRC-32/IEEE 802.3, `pkg/yow/patch/patch.go:118`).
Recomputing CRC-32/IEEE over bytes `0x00`–`0x63` of the real file reproduces
`0xacb5618f`, the value stored at `0x64`. So the "header CRC" is a plain
whole-range CRC-32 over the 100 bytes that precede it, not a padded or
partial-block scheme.

## Section payloads and their CRCs (observed)

Every section's own CRC field is likewise a **plain CRC-32/IEEE over the
exact `[start, start+size)` byte range**, with no padding needed to make it
match — this matches `crc_matches_with_padding_bytes: [0]` for all four
sections in `evidence/sections.json`, and matches `inspectWBS05S`'s own
check, `crc(data[start:start+size]) != s.crc`.

| Section | File range | Size | Load base (ISA) | CRC-32/IEEE |
| --- | --- | --- | --- | --- |
| `app` | `0x68`–`0x75a27` | 481,728 B | `0x8004000` (armv7e-m, observed from `assumed_base`/`assumed_variant` in `evidence/sections.json`; confirmed against the vector table, see `02-memory-and-boot.md`) | `0x7a5357bf` |
| `bl` | `0x75a28`–`0x79a27` | 16,384 B | `0x8000000` (armv7e-m) | `0x44830a96` |
| `wifi` | `0x79a28`–`0xe46bb` | 437,396 B | `0x0` (armv7-m, per tool; see `02-memory-and-boot.md` for why this base/ISA call is doubtful) | `0x2abeec19` |
| `bt` | `0xe46bc`–`0xf01ef` | 47,924 B | n/a — vendor Bluetooth radio config/patch blob, no vector table (see below) | `0x90ff630a` |

Every one of these ranges reproduces its header CRC exactly against the raw
file bytes (hand-recomputed, not just taken from `sections.json`).

## Application identity checks (observed)

`inspectWBS05S` additionally requires, inside the `app` section itself:

- `app.start == 0x68` — **true**.
- the word at `0x10` (the app record's CRC field) equals the word at `0x68`
  (app payload start) — **both are `0x7a5357bf`**, i.e. the app's CRC is
  also mirrored as literally the first word of the app payload.
- the word at `app.start` (`0x68`) equals the recipe's expected initial stack
  pointer — **`0x20030000`**, same value the centrally-produced vector table
  (`evidence/application/003-inspect_firmware_vector_table.json`) reports as
  `initial_stack_pointer`.
- the word at `app.start+4` (`0x6c`) is odd (Thumb bit set) — **`0x0801010d`**,
  odd as required; stripped of the Thumb bit this is `0x801010c`, exactly the
  `reset_code_address` the vector-table tool independently derived.
- the last word of the app payload (`app.start+app.size-4`) equals the
  section's `detail`/version field — **both are `0xab` = 171**, i.e. the
  application payload's own trailing word restates its version number.

All five checks pass byte-for-byte on this file, which is exactly why the
live `inspect` run above classified it `known_stock` rather than erroring.

## End marker and trailing hash (observed)

The end-marker record's `end` field (`0xf01f0`) equals `bt.start + bt.size`
(`0xe46bc + 0xbb34 = 0xf01f0`), as `inspectWBS05S` requires
(`bt.start+bt.size != end` is rejected). From `end` to `end+64`
(`0xf01f0`–`0xf0230`) sits a 64-byte trailing value DexaFix's comment
describes as "a trailing hash that is not the vendor's" — i.e. not literally
the SHA-256 the inspector itself reports for the whole file, but a
vendor-computed value DexaFix does not try to recompute or verify, only
bound (`end+64 > n` is the only check). Per the "never record a secret's
value" rule, and because this is unverified vendor material rather than a
confirmed DexaFix-meaningful secret: **offset `0xf01f0`, size 64 bytes,
SHA-256 of those 64 bytes is
`15ff2cb2efef83b566118f20e28c65d102d32f4b5dd15ab48c0147949ce322e1`** — kind
and hash only, not reproduced here. *Unknown*: what hash/MAC algorithm or key
produced it; DexaFix's own code does not interpret it either.

## Every byte accounted for (observed)

```
0x00000 – 0x00067  (104 B)  header (magic, 2 section records, end marker, 2 section records, header CRC)
0x00068 – 0x75a27  (481728 B) app section payload   (== app.start, app.size)
0x75a28 – 0x79a27  (16384 B)  bl section payload     (== bl.start, bl.size)
0x79a28 – 0xe46bb  (437396 B) wifi section payload   (== wifi.start, wifi.size)
0xe46bc – 0xf01ef  (47924 B)  bt section payload     (== bt.start, bt.size)
0xf01f0 – 0xf022f  (64 B)     trailing hash
                              ───────────────
                              0xf0230 = 983600 B = exact file size
```

`end + 64 == 983600` exactly, with **zero bytes unaccounted for** and no
padding anywhere in the container (every section's `start` immediately
follows the previous section's end; the header itself is immediately
followed by `app.start = 0x68`). This matches
`crc_matches_with_padding_bytes: [0]` for every section in
`evidence/sections.json`: no section needed extra padding bytes folded into
its CRC window because the CRC window is exactly `[start, start+size)` with
no gaps either side.

## Section roles (confirming the provisional names)

The tag values resolve through `inspectWBS05S`'s own table
(`names := map[uint32]string{0x100001: "app", 0x100004: "bl", 0x10000D: "wifi", 0x10000E: "bt"}`),
so the mapping from tag to role is **observed from DexaFix's source**, not
guessed:

- `0x100001` → **`application`** (the brief's provisional name matches; tag
  `app`). Confirmed independently by its vector table, reset address and
  stack pointer (see `02-memory-and-boot.md`), and by application-level
  strings (Withings cloud protocol, WICED Wi-Fi host driver, screen/UI code —
  see `04`–`09`).
- `0x100004` → **`bootloader`**. Confirmed by strings `[BL] …`, `[FW] …`,
  `BOOTHELLO`, `[Withings] Bootloader version : %d` at
  `evidence/bootloader/…`, and by its own vector table/reset address.
- `0x10000D` → **`wifi`**. The carved blob's strings identify it precisely as
  Broadcom/Cypress **BCM43430A1** combo-chip firmware (`'wl%d: Broadcom
  BCM%s 802.11 Wireless Controller %s (%s)\n'`,
  `'43430a1-roml/sdio-g-pool-…Version: 7.45.96_TOB … FWID: 01-cb831533'`) —
  i.e. this is firmware *for the separate Wi-Fi radio chip*, not STM32 code
  for the main MCU, which is why its `assumed_base`/`assumed_variant`
  (`0x0`, armv7-m) in `evidence/sections.json` look unlike the other two ARM
  sections (see `02-memory-and-boot.md`).
- `0x10000E` → **`bluetooth`**. Confirmed as a radio firmware/config blob,
  not STM32 code: strings `BRCMcfgS`, `BRCMcfgD`,
  `'4BCM43436S 26MHz Withings BT5.2 [Version: 1018.1043]'` identify it as a
  Broadcom **BCM43436S** Bluetooth controller config/patch blob (a `.hcd`
  "BRCM" config structure). This is the brief's expected "data/radio blob"
  exception: it has no `decompiled/bluetooth/` directory and no
  Ghidra-recognised functions, and its architecture-candidate scan
  (`evidence/bluetooth/002-inspect_firmware_architecture_candidates.json`)
  only finds a low-confidence Thumb instruction-signature census over the
  whole blob that the tool itself flags as insufficient to establish an
  ARM M-profile image (`raw_binary_support.admitted_today: false`) — i.e.
  it is not a directly-executable Cortex-M image by itself.

## Open questions

- *Unknown*: the exact algorithm/key behind the 64-byte trailing value at
  `0xf01f0`. DexaFix's own inspector does not interpret it either, beyond
  bounds-checking its placement.
- *Unknown*: why the header's two section records that are **not** adjacent
  to their end-marker neighbour in header order (`app`, `bl`, *end*, `wifi`,
  `bt`) were laid out that way — cosmetic only, with no effect on parsing.
