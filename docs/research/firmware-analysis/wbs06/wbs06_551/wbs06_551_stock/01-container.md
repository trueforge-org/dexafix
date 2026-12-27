# Container format — `wbs06_551_stock.bin`

Status: **observed** unless marked otherwise. Every byte of the 838,532-byte
file is accounted for below. All offsets are file offsets unless stated.

## Identity

| Field | Value |
| --- | --- |
| File | `firmware-files/wbs06_551_stock.bin` |
| Size | 838,532 bytes (`0xCCB84`) |
| SHA-256 | `670c1baf639130873ca74e5ce352541d8f7804e8faaedb7ab4e5f1dbb86b7c27` |
| Model | WBS06 ("Withings Body", Classic/Bluetooth-era build) |
| Container version (word at `0x08`) | 551 |

**Cross-check (observed):** `go run ./tools/yowfirmware inspect --model WBS06
firmware-files/wbs06_551_stock.bin` returns:

```json
{
  "model": "WBS06",
  "version": 551,
  "size": 838532,
  "sha256": "670c1baf639130873ca74e5ce352541d8f7804e8faaedb7ab4e5f1dbb86b7c27",
  "bootloader": 4,
  "classification": "known_stock"
}
```

`classification: known_stock` means this exact SHA-256 is one of DexaFix's
`stockProfiles["WBS06"]` entries in `pkg/yow/patch/patch.go` (not the baseline
stock image the WBS06 recipe patches, which is v1181 — see
`pkg/yow/profile/firmware.go:56`). The comment on that entry says v551 carries
an **older BCM4343A1 Bluetooth payload**; Wi-Fi and bootloader are bit-identical
to the v1181 baseline (confirmed below by SHA-256 match against
`wbs04_2231_stock/wifi` and `wbs06_1181_stock/bootloader`, which is also why
REA's evidence folders for `wifi/` and `bootloader/` carry `copied-from.txt`
pointers instead of their own Ghidra run — the bytes are identical, so the
central pass reused the earlier analysis rather than re-running Ghidra).

## Parser: the legacy four-section container

The container shape is `pkg/yow/patch/legacy.go` `inspectLegacy` (a Go
translation of YOW's `bridge/src/yow_bridge/firmware/__init__.py#inspect`,
`// yow:mirror`). It is **not** the WBS13/WBS05S container (those have their
own `wbs13.go` / `wbs05s.go` parsers); WBS06 is the one legacy family still
using this four-section layout, together with WBS04. I ran the parser
read-only (`inspect`, above) and separately recomputed every field and CRC
from the raw bytes (`python3`, CRC-32/IEEE via `zlib.crc32`, little-endian
`u32`) to confirm the code's own account of what it checks; both agree
byte-for-byte.

### Fixed header, `0x00`–`0x8C`

| Offset | Size | Field | Value | Check |
| --- | --- | --- | --- | --- |
| `0x00` | 4 | total file size | `0xCCB84` (838532) | must equal `len(data)` |
| `0x04` | 4 | container kind/format | `0x1` | must equal 1 |
| `0x08` | 4 | firmware **version** | `551` | must be in `1..0xFFFFFF` |
| `0x0C` | 4 | application section start (duplicate of record 0's `start`) | `0x84` | — |
| `0x10` | 4 | application size (duplicate of record 0's `size`) | `0x6B9DC` (440796) | must equal `records[0].size` |
| `0x14` | 4 | application CRC (duplicate of record 0's `crc`) | `0xEB16BA0E` | must equal `records[0].crc` |
| `0x18` | 4 | Wi-Fi section start (duplicate of record 1's `start`) | `0x6BA60` | must equal `records[1].start` |
| `0x1C` | 4 | Wi-Fi section size (duplicate of record 1's `size`) | `0x58D1D` (363805) | must equal `records[1].size` |
| `0x20` | 4 | Bluetooth section start (duplicate of record 2's `start`) | `0xC4780` | must equal `records[2].start` |
| `0x24` | 4 | Bluetooth section size (duplicate of record 2's `size`) | `0x43FD` (17405) | must equal `records[2].size` |
| `0x28` | 4 | CRC-32/IEEE of bytes `[0x00, 0x28)` | `0x1D5634D5` | recomputed, matches |
| `0x2C` | 4 | magic | `0x500001` | must equal exactly |
| `0x30`–`0x7F` | 4×20 | the four **section records** (below) | — | — |
| `0x80` | 4 | CRC-32/IEEE of bytes `[0x2C, 0x80)` (the magic word + the 4 records) | `0x2A8D72FF` | recomputed, matches |
| `0x84` | 4 | application entry: initial **stack pointer** (`MSP`) | `0x20010000` | must equal the WBS06 profile's `StackPointer` |
| `0x88` | 4 | application entry: **reset vector** (Thumb, bit 0 set) | `0x00016E55` → target `0x16E54` | checked against flash bounds, see `02-memory-and-boot.md` |

So the header is *not* "magic + length" in the usual sense — it is two
independent CRC-32 covered regions (`[0,0x28)` and `[0x2C,0x80)`) that each
self-check a block of duplicated/derived fields, plus a whole-file CRC at the
very end (`data[n-4:]`, see below) that covers everything except itself.
`crc_matches_with_padding_bytes: [0]` for both `application` and `bootloader`
in `evidence/sections.json` records that their own per-section CRCs (next
section) match with **0** padding bytes beyond the naive `data[start:end]`
range — i.e. no scheme adjustment was needed for those two kinds.

### Section records, `0x30`–`0x7F` (20 bytes each)

Each record is `{kind: u32, start: u32, size: u32, crc: u32, detail: u32}`
(`pkg/yow/patch/legacy.go` `section` struct and `u32` reads at `at, at+4,
at+8, at+12, at+16`):

| # | Offset | kind | start | size | crc32 (own section) | detail | Role (inferred from `kind`/evidence) |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 0 | `0x30` | `0x100001` | `0x84` | 440,796 | `0xEB16BA0E` | 551 (= firmware version) | **application** — the Cortex-M4 MCU application image |
| 1 | `0x50` | `0x100002` | `0x6BA60` | 363,805 | `0x8DC2465E` | 0 | **wifi** — Broadcom BCM43430A1 Wi-Fi coprocessor blob |
| 2 | `0x64` | `0x100003` | `0xC4780` | 17,405 | `0x24C1D05F` | 0 | **bluetooth** — BCM4343A1 Bluetooth controller payload (v0 = the "older" payload the stock-profile entry calls out) |
| 3 | `0x78` | `0x100004` | `0xC8B80` | 16,384 | `0xC1942187` | 4 (= bootloader version) | **bootloader** |

The `kind` values `0x100001`..`0x100004` match `r.kind != uint32(0x100001+i)`
in `inspectLegacy`, confirming the provisional section names in
`evidence/sections.json` (`application`, `wifi`, `bluetooth`, `bootloader`)
are exactly what the code expects at each position — **confirmed**, not just
a naming hypothesis.

**CRC scheme per record, confirmed by rerunning the checker's logic:**
`crc(data[start:end]) == records[i].crc`, where `end` is the **next record's
`start`** for records 0–2, and `n-4` (i.e. just before the whole-file
trailing CRC) for record 3. This is why `crc_matches_with_padding_bytes` is
`[3]` (3 extra bytes) for `wifi` and `bluetooth` in `evidence/sections.json`:
their nominal `size` field (`363805`, `17405`) is a few bytes short of the gap
to the next record's start, and the actual CRC'd range runs to the next
record boundary, 3 bytes further, i.e. the record's own `crc` covers
`[start, next_start)`, not `[start, start+size)`. Concretely:

- record 1 (wifi): `size=363805` (`0x58D1D`), but `end = records[2].start -
  records[1].start = 0xC4780 - 0x6BA60 = 0x58D20` (363,808) — a 3-byte gap.
- record 2 (bluetooth): `size=17405` (`0x43FD`), `end = records[3].start -
  records[2].start = 0xC8B80 - 0xC4780 = 0x4400` (17,408) — again a 3-byte
  gap.
- records 0 and 3 have no such gap (`application`'s declared size reaches
  exactly `records[1].start`; `bootloader`'s declared size reaches exactly
  `n-4`), which is why their `crc_matches_with_padding_bytes` is `[0]`.

The 3 trailing pad bytes after `wifi` and after `bluetooth` are 0-filled
alignment, included in the neighbour's CRC coverage but outside the payload
the section record calls its own "size". (observed, from the byte
differences above; the pad bytes' content was not separately inspected byte
by byte, but their count is exact from the arithmetic.)

### Cross-field redundancy checks `inspectLegacy` also makes

- `u32(0x18)==records[1].start`, `u32(0x1C)==records[1].size`,
  `u32(0x20)==records[2].start`, `u32(0x24)==records[2].size` — the header's
  "legacy radio offsets" duplicate records 1 and 2 (`Legacy radio offsets
  mismatch` branch). **Confirmed** against the bytes above.
- `u32(0x10)==app.size`, `u32(0x14)==app.crc` — the header's app
  size/CRC duplicate record 0 (`Legacy application size/CRC mismatch`).
  **Confirmed**.
- `app.detail == version` and `u32(appEnd-4) == version`: the last 4 bytes of
  the **application section itself** (file offset `app.start+app.size-4 =
  0x84+440796-4 = 0x6BA5C`) repeat the firmware version word. Read: `551`
  (confirmed — this is also the `RuntimeVersionOffset` the WBS06
  `stockProfiles` entry pins for this exact SHA-256, `0x84 + 440796 - 4`).
- `u32(0x84) == p.StackPointer` (the profile's expected initial SP for
  WBS06) and the reset vector at `0x88` must satisfy `reset&1==1` (Thumb) and
  `0x4000 <= (reset&~1) < app.size+0x4000` (falls inside the mapped
  application window once relocated to its load base `0x4000`; see
  `02-memory-and-boot.md`).
- `u32(boot.start+boot.size-4) == p.Bootloader` — the last 4 bytes of the
  **bootloader section** repeat its own version (4), matching `detail=4` in
  record 3 and the profile's `Bootloader: 4` for WBS06
  (`pkg/yow/profile/profile.go:68`).
- Whole-file CRC: `crc(data[:n-4]) == u32(n-4)`. Recomputed: `0x67C24C81`,
  matches the last 4 bytes of the file exactly. This is the only check that
  covers the trailing padding after the bootloader section as well as every
  earlier byte (everything except itself).

### Byte accounting (every byte of the 838,532-byte file)

| Range | Bytes | Content |
| --- | --- | --- |
| `[0x00, 0x84)` | 132 | fixed header + 4 section records (above) |
| `[0x84, 0x6BA60)` | 440,796 | **application** section payload (record 0) |
| `[0x6BA60, 0xC4780)` | 363,808 | **wifi** section: 363,805-byte payload (record 1's `size`) + 3 bytes pad, both CRC'd together as the gap to record 2's start |
| `[0xC4780, 0xC8B80)` | 17,408 | **bluetooth** section: 17,405-byte payload (record 2's `size`) + 3 bytes pad, CRC'd together as the gap to record 3's start |
| `[0xC8B80, 0xCCB80)` | 16,384 | **bootloader** section payload (record 3), exactly reaches `n-4` |
| `[0xCCB80, 0xCCB84)` | 4 | whole-file CRC-32 (trailer) |

Sum: `132 + 440796 + 363808 + 17408 + 16384 + 4 = 838532` = file size. Every
byte is covered by exactly one row above; no unaccounted gaps.

## Open questions

- The exact 3 pad bytes after `wifi` and after `bluetooth` were not read
  individually; from the entropy/string evidence they sit inside regions
  REA's byte-entropy pass did not flag as anomalous, consistent with
  zero-fill, but this is **inferred**, not read byte-by-byte here.
- Whether build tooling ever emits a `wifi`/`bluetooth` size that reaches the
  record boundary exactly (0-byte pad) on some other version is **unknown**;
  only this image and its siblings in `evidence/*/copied-from.txt` were
  checked.
