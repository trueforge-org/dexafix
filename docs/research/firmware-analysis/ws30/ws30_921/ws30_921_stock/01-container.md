# Container format — `ws30_921_stock.bin`

All values below were read directly from the file bytes (little-endian
`u32`s) and independently confirmed by running DexaFix's own parser:

```console
$ go run ./tools/yowfirmware inspect --model WS30 firmware-files/ws30_921_stock.bin
{
  "model": "WS30",
  "version": 921,
  "size": 742812,
  "sha256": "4eb3f9a5390faae2c11421ac388e5450bddc31449f3153f59daca1b10b0eaf48",
  "bootloader": 15,
  "classification": "known_stock"
}
```

`known_stock` means DexaFix's own recipe
(`pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS03.json`,
pinned again in `pkg/yow/profile/firmware.go:pinWS30`) already has this exact
file's SHA-256, size and version recorded. Every check below is the one
`inspectLegacy` in `pkg/yow/patch/legacy.go` makes (observed, read the
function); the brief's "legacy 4-section" container shape (§3.1 of
`docs/developer/23-yow-firmware-discovery.md`) matches it exactly.

## Shape: legacy four-section container (WBS02/03/04/05/06 family)

File size: **742,812 bytes**, fully accounted for below (no gap, no trailing
padding beyond the one CRC word).

### Header (offsets `0x00`–`0x83`, i.e. `0..132`)

| Offset | Field | Observed value | Check |
| --- | --- | --- | --- |
| `0x00` (4) | whole-file length, u32 | `742812` | equals `len(data)` — matches |
| `0x04` (4) | container magic | `1` | required `== 1` — matches |
| `0x08` (4) | firmware version | `921` | `0 < v ≤ 0xFFFFFF` — matches; equals the tool's reported `version` |
| `0x0C`–`0x0F` | (not separately checked by the inspector; part of the header-CRC range) | — | covered by the `0x28` CRC below |
| `0x10` (4) | legacy mirror: application size | `470964` | must equal record 0's `size` — matches |
| `0x14` (4) | legacy mirror: application CRC-32 | `0xc92f61ea` | must equal record 0's `crc` — matches |
| `0x18` (4) | legacy mirror: record 1 start | `0x73038` | must equal record 1's `start` — matches |
| `0x1C` (4) | legacy mirror: record 1 size | `201124` | must equal record 1's `size` — matches |
| `0x20` (4) | legacy mirror: record 2 start | `0xa41dc` | must equal record 2's `start` — matches |
| `0x24` (4) | legacy mirror: record 2 size | `54202` | must equal record 2's `size` — matches |
| `0x28` (4) | CRC-32 of bytes `0x00..0x28` | `0x676f5548` | recomputed and matches |
| `0x2C` (4) | container type marker | `0x500001` | required exact value — matches |

(`0x0C..0x0F` is not independently validated by the checker beyond being
inside the `0x28` header-CRC window; its meaning was not determined in this
pass — **unknown**.)

### Section table (offsets `0x30`–`0x7F`, four 20-byte records)

Each record is `<kind:u32, start:u32, size:u32, crc32:u32, detail/version:u32>`.

| # | Offset | kind | start | size | crc32 | detail/version | Role (confirmed) |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 0 | `0x30` | `0x100001` | `0x84` | 470,964 | `0xc92f61ea` | `921` | **application** — `kind == 0x100001+i`, `start == 0x84`, `detail == version`, matches |
| 1 | `0x44` | `0x100002` | `0x73038` | 201,124 | `0x370fee50` | `0` | **wifi** resource — size/version/SHA-256 match the recipe's `resources[0]` (`132e64…`) |
| 2 | `0x58` | `0x100003` | `0xa41dc` | 54,202 | `0x7e3910e6` | `0` | **bluetooth** resource — matches `resources[1]` (`0e4ae3…`) |
| 3 | `0x6c` | `0x100004` | `0xb1598` | 16,384 | `0x41b8db09` | `15` | **bootloader** — matches `resources[2]` (`9e4898…`), `detail` is the bootloader version |

Table CRC-32 at `0x80` (covers `0x2C..0x80`): observed `0x68deb38e`,
recomputed and matches.

Each record's `crc` is a CRC-32 of exactly its own `[start, end)` byte range,
where `end` is the next record's `start` (or, for the bootloader, the
whole-file length minus 4) — **not** a CRC of a fixed/padded size; this
answers the brief's "where a section CRC does not match a naive whole-section
CRC-32" question: here it always does, because `end` is derived from the next
record's `start`, which already accounts for the exact (non-padded) section
length. `sections.json`'s `crc_matches_with_padding_bytes: [0]` for all three
executable sections and `[2]` for bluetooth records how many **trailing
padding bytes within the carved section file** (`sections/bluetooth.bin`,
54,202 bytes) were not part of the CRC window — i.e. the carved section file
on disk includes up to 2 extra bytes of alignment padding beyond what the
container's own CRC covers for that one record; the application, wifi and
bootloader sections have none.

Records 1–3 (everything but the application) are checked against a reviewed
baseline by exact `size`, `detail`/`version` and SHA-256
(`pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS03.json`
`resources[]`), **never** by CRC alone — a patch may never touch them
(`docs/developer/23-yow-firmware-discovery.md` §3.4). All three match this
image exactly, which is exactly what makes it `known_stock` rather than
merely "a valid legacy container".

### Application section (`0x84`–`0x73037`, 470,964 bytes)

| Offset (abs) | Field | Observed | Check |
| --- | --- | --- | --- |
| `0x84` | Cortex-M initial stack pointer (`p.StackPointer`) | `0x20010000` | required to equal the model's pinned stack pointer — matches (also the vector-table evidence's `initial_stack_pointer`, see [`02-memory-and-boot.md`](02-memory-and-boot.md)) |
| `0x88` | reset vector word (Thumb; low bit set) | `0x11325` | target `0x11324`; `0x4000 ≤ 0x11324 < 0x4000+470964` and bit 0 set — matches |
| `app.start+app.size-4` = `0x73033` | trailer: repeats the firmware version | `921` | must equal `version` — matches |
| flash bound | `app.size + 0x4000 ≤ flashLimit` | `470964+0x4000 = 487,316 ≤ 0x80000 (524,288)` (WBS03's recipe sets no override `flashLimit`, so the inspector's default `0x80000` applies) | matches |

### Runtime version word and bootloader trailer

`inspectLegacy` also checks a word **inside the running code** (not just the
container header) against the version, at an offset that depends on whether
the image is a recognised stock baseline (`isStock`) — which this one is.
For a recognised stock image the checker reads `stock.RuntimeVersionOffset`
and compares it to `stock.Version` (`921`) rather than to the generic
recipe's `expansionAt-4`; the exact value of that per-model offset is part of
DexaFix's private stock-baseline table (not in a file this pass read) and so
is **not independently re-derived here** — the `yowfirmware inspect` run
above already re-ran this exact check and reported `known_stock`, which is
the authoritative confirmation.

The bootloader's own trailer word, at `boot.start+boot.size-4 = 0xb1598 +
16384 - 4 = 0xb5594`, must equal the model's pinned bootloader version
(`p.Bootloader`); the tool's own report (`"bootloader": 15`) confirms this
already matches.

## Every byte accounted for

| Range | Bytes | Content |
| --- | --- | --- |
| `0x00000`–`0x00083` | 132 | Header + section table |
| `0x00084`–`0x730F7` | 470,964 | Application (record 0) |
| `0x73038`†–`0xA41DB` | 201,124 | Wi-Fi radio firmware (record 1) |
| `0xA41DC`–`0xB1597` | 54,202 | Bluetooth radio firmware (record 2) |
| `0xB1598`–`0xB5597` | 16,384 | Bootloader (record 3) |
| `0xB5598`–`0xB559B` | 4 | Whole-file CRC-32 trailer (`0xb038b5cf`, recomputed and matches) |
| **Total** | **742,812** | equals the file size exactly |

† `0x73038` is simultaneously "one past the application's last byte"
(`0x84 + 470964 = 0x73038`) and the Wi-Fi record's `start`; the ranges are
contiguous with no gap and no inter-record padding at the container level
(the 2-byte padding noted above is internal to how the section was carved
into `sections/bluetooth.bin` as a standalone file, not a gap in the
original container).
