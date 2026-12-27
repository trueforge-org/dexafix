# Container format — `ws50_1721_stock.bin`

Identity: SHA-256 `4aa0d7548c5e093c1740b28101686908f6005d038f4b11a213595704bb690d86`,
752,448 bytes. **observed**: this is byte-identical to the stock image DexaFix's
own recipe pins for model `WS50` (`pkg/yow/profile/firmware.go`,
`pinWS50.Stock`), and `go run ./tools/yowfirmware inspect --model WS50
firmware-files/ws50_1721_stock.bin` reports:

```json
{
  "model": "WS50", "version": 1721, "size": 752448,
  "sha256": "4aa0d7548c5e093c1740b28101686908f6005d038f4b11a213595704bb690d86",
  "bootloader": 12, "classification": "known_stock"
}
```

So this image **is** the pinned WBS02 baseline the brief names, and every
field DexaFix's parser checks (`pkg/yow/patch/legacy.go`, `inspectLegacy`,
mirrors `bridge/src/yow_bridge/firmware/__init__.py#inspect`) was re-derived
by hand below and matches, byte for byte. **observed** throughout this
section; all offsets are file offsets unless marked VA (virtual/load address
= file offset + section `assumed_base`).

## Container shape: "legacy 4-section"

This is the older Withings scale container: a 0x84-byte header + record
table, four fixed-role section records (`application`, `wifi`, `bluetooth`,
`bootloader`), then the four sections back to back, then a 4-byte whole-file
CRC-32. **observed**, cross-checked against `legacy.go` and the raw bytes.

### Header, offsets `0x00`–`0x83` (132 bytes)

| Offset | Field | Value (this image) | Check in `legacy.go` |
| --- | --- | --- | --- |
| `0x00` (u32) | total file size | `0xb7b40` = 752,448 | must equal `len(data)` — matches |
| `0x04` (u32) | header format tag | `1` | must be `1` — matches |
| `0x08` (u32) | **firmware version** | `1721` | must be in `(0, 0xFFFFFF]` — matches |
| `0x0C`–`0x27` | unused by the checked fields | — | not referenced by `inspectLegacy` |
| `0x10` (u32) | duplicate of application section size | `480600` | must equal record 0's `size` — matches |
| `0x14` (u32) | duplicate of application section CRC | `0x2a6b92cc` | must equal record 0's `crc` — matches |
| `0x18` (u32) | duplicate of wifi section start | `0x755dc` | must equal record 1's `start` — matches |
| `0x1C` (u32) | duplicate of wifi section size | `201124` | must equal record 1's `size` — matches |
| `0x20` (u32) | duplicate of bluetooth section start | `0xa6780` | must equal record 2's `start` — matches |
| `0x24` (u32) | duplicate of bluetooth section size | `54202` | must equal record 2's `size` — matches |
| `0x28` (u32) | CRC-32 of bytes `[0x00, 0x28)` | `0xc4590e86` | recomputed and matches |
| `0x2C` (u32) | container-family magic | `0x500001` | must equal `0x500001` — matches (this is the "legacy" family tag the parser keys on) |
| `0x30`–`0x7F` | 4 section records, 20 bytes each (see below) | — | — |
| `0x80` (u32) | CRC-32 of bytes `[0x2C, 0x80)` (magic + all 4 records) | `0x53cbf8e3` | recomputed and matches |

So offsets `0x10`–`0x24` are a **flat, pre-table duplicate** of the start/size
pairs for the two radio sections, and of the size/CRC pair for the
application, kept for whatever legacy loader reads the header before parsing
the table; `legacy.go`'s last check (`Legacy radio offsets mismatch` /
`Legacy application size/CRC mismatch`) exists only to confirm that
redundancy. **inferred**: why the duplication exists historically; **observed**:
that it is present and self-consistent in this image.

### Section record table, offsets `0x30`–`0x7F` (4 × 20 bytes)

Each record is `{kind u32, start u32, size u32, crc u32, detail u32}`:

| # | kind | start | size | crc32 | detail | role (assumed/confirmed) |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | `0x100001` | `0x84` | 480,600 | `0x2a6b92cc` | 1721 (= version) | `application` — **confirmed** (reset vector, see below) |
| 1 | `0x100002` | `0x755dc` | 201,124 | `0x370fee50` | 0 | `wifi` — **inferred** (Broadcom BCM4330 WLAN blob, strings-confirmed, see `04-*`) |
| 2 | `0x100003` | `0xa6780` | 54,202 | `0x7e3910e6` | 0 | `bluetooth` — **inferred** (Broadcom BCM4330 BT blob, strings-confirmed) |
| 3 | `0x100004` | `0xb3b3c` | 16,384 | `0x283accd1` | 12 (= bootloader version) | `bootloader` — **confirmed** (own vector table + boot-mode strings) |

`kind` is `0x100001 + i` for record `i`, exactly as `legacy.go` requires
(`r.kind != uint32(0x100001+i)`). `detail` carries the **version** for the
application (equal to the header's version word) and the **bootloader
version** (12) for the last record; it is `0` for the two radio blobs, which
have no version of their own in this container (the radio firmware's own
embedded version strings are internal to the blob, e.g. the BCM4330 DHD
string at wifi VA `0x31126`: `"...Version: 5.90.195.104 CRC: d93cb1ab Date:
Mon 2012-08-27..."` — **observed**, not the same number as `detail`).

### How each section's CRC range is actually computed — accounts for the 2 padding bytes

`legacy.go`'s loop does **not** CRC exactly `size` bytes from `start`; for
sections 0–2 it CRCs from `start` to the **next record's `start`**, and only
the last section (bootloader) is CRC'd to `len(data)-4`:

```go
end := uint64(n - 4)
if i < 3 { end = uint64(records[i+1].start) }
... crc(data[start:end]) != r.crc
```

For `application` and `wifi` this makes no difference here (next section
starts exactly `size` bytes later). For `bluetooth` it does: `start +
size = 0xa6780 + 54202 = 0xb3b3a`, but the next record (`bootloader`) starts
at `0xb3b3c` — **2 bytes later**. So the bluetooth section's checked CRC
range is `[0xa6780, 0xb3b3c)`, i.e. the recorded 54,202 bytes **plus 2 padding
bytes**, which is exactly what `evidence/sections.json` reports for
`bluetooth`: `"crc_matches_with_padding_bytes": [2]`. Recomputing CRC-32 over
`data[0xa6780:0xb3b3c]` reproduces `0x7e3910e6`. The other three sections'
`crc_matches_with_padding_bytes` are `[0]` because their ranges already align
with the next record's start (or, for the bootloader, with `len(data)-4`).
**observed** and reproduced by hand.

### Application identity checks (`legacy.go`, application-specific)

- `app.start == 0x84` — matches (the application begins immediately after the
  header/table).
- `app.detail == version` (1721 == 1721) — matches.
- The last 4 bytes of the application section, `data[appEnd-4:appEnd]` where
  `appEnd = 0x84 + 480600 = 0x755dc`, equal `1721` — **observed**: a
  version-word trailer is appended after the application's own vector
  table/code, duplicating the version a third time.
- `data[0x84:0x88]` (the first word *inside* the application, i.e. its vector
  table's initial SP) equals `p.StackPointer` for the model — observed value
  `0x20010000`; DexaFix's `WS50` profile is expected to carry the same
  constant (not read here; `tools/yowfirmware inspect` accepting the image as
  `known_stock` confirms the whole chain, SP included, passed).
- `data[0x88:0x8C]` is the application's reset vector, `0x1461d` (Thumb bit
  set → target `0x1461c`). `legacy.go` requires `0x4000 <= target <
  app.size+0x4000` — `0x1461c` is well inside `[0x4000, 0x759a4)` — matches.
  This is also exactly the `reset_code_address` REA's own vector-table reader
  reports for the application (see `02-memory-and-boot.md`): two independent
  readers agree.

### Runtime/bootloader version cross-check

`legacy.go` also checks a "runtime version" word at `p.ExpansionAt-4` (or,
for a recognised stock image, at `stock.RuntimeVersionOffset`) and the last
4 bytes of the bootloader record against `p.Bootloader`. `tools/yowfirmware
inspect` classifying this file `known_stock` with `"bootloader": 12` means
these passed using DexaFix's own recorded stock baseline for `WS50`; this
report does not re-derive `p.ExpansionAt`/`stock.RuntimeVersionOffset`
(private to the recipe/profile tables) but independently confirms the
bootloader's own trailer word: `data[boot.start+boot.size-4:...]` =
`data[0xb3b3c+16384-4:...]` = `data[0xb77b8:0xb77bc]` → `12`, matching
record 3's `detail` (also `12`). **observed**.

### Trailer, whole-file CRC

`data[n-4:n]` = `data[0xb7b3c:0xb7b40]` = `0x6162605e`; `legacy.go` requires
this to equal `crc(data[:n-4])`, i.e. CRC-32 of every byte except the trailer
itself. Recomputed and matches.

## Full byte accounting (every byte of the 752,448-byte file)

| Range (file offset) | Length | Content |
| --- | --- | --- |
| `0x00`–`0x83` | 132 | Container header + section-record table |
| `0x84`–`0x755db` | 480,600 | `application` section |
| `0x755dc`–`0xa677f` | 201,124 | `wifi` section |
| `0xa6780`–`0xb3b39` | 54,202 | `bluetooth` section (its *recorded* `size`) |
| `0xb3b3a`–`0xb3b3b` | 2 | padding between `bluetooth` and `bootloader` (counted in `bluetooth`'s checked CRC range, not in its recorded `size`) |
| `0xb3b3c`–`0xb77bb` | 16,384 | `bootloader` section |
| `0xb77bc`–`0xb7b3b` | 4 | whole-file CRC-32 trailer |

`132 + 480600 + 201124 + 54202 + 2 + 16384 + 4 = 752448` — every byte of the
file is accounted for. **observed**.

## The 2-byte gap

`data[0xb3b3a:0xb3b3c]` = `FF FF`. **observed**. Consistent with unprogrammed
(erased) flash / alignment filler rather than a meaningful field; **inferred**
that it is pad, not data — there is nothing in `legacy.go` that reads these
two bytes as anything but part of the `bluetooth` CRC range.
