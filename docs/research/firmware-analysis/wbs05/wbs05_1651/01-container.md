# Container format — `wbs05_1651_stock.bin`

Status: **observed** (every byte below was re-derived directly from the file and cross-checked
against `pkg/yow/patch/legacy.go` `Checker.inspectLegacy`, the DexaFix decoder for this exact
container shape).

File: `/workspaces/dexa-fix/firmware-files/wbs05_1651_stock.bin`
Size: `919180` bytes (`0xe068c`)
SHA-256: `6bb1e5a6e70853886144b2b73c15450aae0077c60fc243b957dc291c8600efcc`

## Parser cross-check

```
$ go run ./tools/yowfirmware inspect --model WBS05 firmware-files/wbs05_1651_stock.bin
{
  "model": "WBS05",
  "version": 1651,
  "size": 919180,
  "sha256": "6bb1e5a6e70853886144b2b73c15450aae0077c60fc243b957dc291c8600efcc",
  "bootloader": 6,
  "classification": "known_stock"
}
```

DexaFix classifies this image as `known_stock` for model `WBS05`, firmware version `1651`,
bootloader version `6`. This matches the version/bootloader fields carved into the container
below, and matches the WBS05 fixture in
`pkg/yow/bridge/scale/session_test.go` (`add("WBS05", "WBS05", "Body+", 6, 1651)` —*observed*,
same model/variant/bootloader/firmware tuple used in DexaFix's own tests).

`pkg/yow/patch/legacy.go`'s `inspectLegacy` is the exact code path DexaFix uses for this shape
(`yow:mirror bridge/src/yow_bridge/firmware/__init__.py#inspect` — a translation of YOW's own
container parser). Every check it performs was re-run by hand against the raw bytes (below); all
of them pass, which is why `tools/yowfirmware` returns `known_stock`.

## Byte-exact layout (every byte accounted for, 0 .. 0xe068c)

All offsets are little-endian `uint32` unless noted. All multi-byte values below were read from
the file directly; see the one-off `python3` dump this agent ran against the raw bytes (not
preserved as a script — the numbers are reproduced verbatim here).

### Fixed header, `0x00`–`0x30` (48 bytes)

| Offset | Field (per `legacy.go`) | Value | Meaning |
| --- | --- | --- | --- |
| `0x00` | total container size | `0xe068c` (919180) | equals the file length — checked (`u32(data,0) != n` fails otherwise) |
| `0x04` | container format flag | `0x1` | checked `== 1` (legacy 4-section shape selector) |
| `0x08` | firmware version | `1651` | checked `!= 0` and `<= 0xFFFFFF`; this is the version `yowfirmware` reports |
| `0x0C` | — | `0x84` | **unknown** exact field name in `legacy.go` (not directly asserted by name), but equals the application section's `start` (`0x84`); consistent with a "payload begins here" pointer |
| `0x10` | application size (legacy mirror of record 0's `size`) | `503080` (`0x7ad28`) | checked `== records[0].size` |
| `0x14` | application CRC (legacy mirror of record 0's `crc`) | `0xe3cc855` | checked `== records[0].crc` |
| `0x18` | Wi-Fi section start (legacy mirror of record 1's `start`) | `0x7adac` | checked `== records[1].start` |
| `0x1C` | Wi-Fi section size (legacy mirror of record 1's `size`) | `0x58d1d` (363805) | checked `== records[1].size` |
| `0x20` | Bluetooth section start (legacy mirror of record 2's `start`) | `0xd3acc` | checked `== records[2].start` |
| `0x24` | Bluetooth section size (legacy mirror of record 2's `size`) | `0x8bb9` (35769) | checked `== records[2].size` |
| `0x28` | CRC-32 of bytes `[0x00, 0x28)` | `0x9349fff8` | checked: `u32(data,0x28) == crc(data[:0x28])` |
| `0x2C` | magic / container-kind tag | `0x500001` | checked `== 0x500001` |

Fields at `0x10`..`0x24` are a **duplicate, legacy-compatible mirror** of the first three section
records that follow at `0x30` (`legacy.go` line 85–90: `"Legacy radio offsets mismatch"` /
`"Legacy application size/CRC mismatch"`). This is why the brief's "legacy 4-section" label is
confirmed by the code itself, not only by convention.

### Section record table, `0x30`–`0x80` (4 × 20 bytes)

Each record is `{kind:u32, start:u32, size:u32, crc:u32, detail:u32}` (`legacy.go`'s `section`
struct order is `kind, start, size, crc, detail`).

| # | Offset | kind | start | size | crc32 | detail | Role |
| - | - | - | - | - | - | - | - |
| 0 | `0x30` | `0x100001` | `0x84` | `503080` | `0x0e3cc855` | `1651` | **application** (`detail` = firmware version, matches header `0x08`) |
| 1 | `0x44` | `0x100002` | `0x7adac` | `363805` | `0x8dc2465e` | `0` | **wifi** (radio blob, no version) |
| 2 | `0x58` | `0x100003` | `0xd3acc` | `35769` | `0x37e5fffe` | `0` | **bluetooth** (radio blob, no version) |
| 3 | `0x6c` | `0x100004` | `0xdc688` | `16384` | `0xcc327c8d` | `6` | **bootloader** (`detail` = bootloader version, matches `yowfirmware`'s `"bootloader": 6`) |

`legacy.go` requires `kind == 0x100001+i` for record `i`, `start >= 0x84`, and the record's CRC to
cover `[start, end)` where `end` is the *next* record's `start` (or `n-4` for the last record).
This matches `sections.json`'s `crc_matches_with_padding_bytes` field exactly (below).

At `0x80` (right after the table): CRC-32 of bytes `[0x2C, 0x80)` (the magic word + all four
records) = `0xac3cb6c0`. **Observed**, matches `legacy.go`'s
`u32(data, 0x80) != crc(data[0x2C:0x80])` check.

### Payload, `0x84`–`0xe0688` (919,044 bytes)

The four sections are packed back-to-back, each followed by 0–3 zero/padding bytes to the next
4-byte boundary before the next section begins (or before the trailing CRC for the last one):

| Section | File range | Size | Padding after it | Next starts at |
| --- | --- | --- | --- | --- |
| application | `[0x84, 0x7adac)` | 503080 | **0** | `0x7adac` (wifi, exact) |
| wifi | `[0x7adac, 0xd3ac9)` | 363805 | **3** bytes (`0xd3ac9`–`0xd3acc`) | `0xd3acc` (bluetooth) |
| bluetooth | `[0xd3acc, 0xdc685)` | 35769 | **3** bytes (`0xdc685`–`0xdc688`) | `0xdc688` (bootloader) |
| bootloader | `[0xdc688, 0xe0688)` | 16384 | **0** | ends exactly at `n-4` |

This matches `evidence/sections.json`'s `crc_matches_with_padding_bytes` field for every section
(`application`: `[0]`, `wifi`: `[3]`, `bluetooth`: `[3]`, `bootloader`: `[0]`) — i.e. each
section's CRC-32 covers the section bytes *plus* that many trailing padding bytes before the next
aligned boundary, which is exactly `legacy.go`'s `crc(data[start:end])` where `end` is the next
record's `start` (so the padding bytes are silently folded into the CRC window of the section
before them, never covered by a CRC of their own).

### Trailer, last 4 bytes (`0xe0688`–`0xe068c`)

Whole-file CRC-32 of bytes `[0x00, n-4)` = `0xec02974c`. **Observed**, matches `legacy.go`'s
`u32(data, n-4) != crc(data[:n-4])` check.

### Application identity/version checks inside the application section

- `0x84`..`0x88` (first word of the application section): initial stack pointer `0x20010000`.
  `legacy.go` requires `u32(data, 0x84) == p.StackPointer` (the model's expected SP).
- `0x88`..`0x8c`: reset vector `0x19a4d` (Thumb bit set; code target `0x19a4c`). `legacy.go`
  requires this to be odd (Thumb), and `0x4000 <= target < app.size + 0x4000`; `0x19a4c` is well
  inside the 503080-byte application image based at `0x4000`, so it passes.
- Last 4 bytes of the application section (`appEnd-4` = `0x7ada8`): application-embedded version
  word, must equal `1651` (`u32(data, appEnd-4) != version`) — this is a second, independent copy
  of the firmware version baked into the application image itself, not just the container header.
- `boot.start + boot.size - 4` (bootloader section's last 4 bytes, `0xe0684`): must equal the
  model's expected bootloader version (`p.Bootloader`) — this is where the `detail=6` in record 3
  is cross-checked against a second copy inside the bootloader image.

All of the above pass for this image (confirmed by `tools/yowfirmware inspect` returning
`"classification": "known_stock"` rather than an error).

## Radio/bootloader baseline check (`legacy.go` lines 47–60)

For non-application sections (wifi, bluetooth, bootloader), `legacy.go` also requires the
section's size, `detail` (version) and SHA-256 digest to equal either the model's recipe baseline
(`p.Resources[i-1]`) or a recorded "older stock" baseline (`stock.Resources[i-1]`) keyed by this
exact file's SHA-256. Since `wifi` and `bluetooth` carved out of this image are **byte-identical**
to the sections already analysed under `wbs04_2231_stock/{wifi,bluetooth}.bin` (see
`evidence/wifi/copied-from.txt`, `evidence/bluetooth/copied-from.txt` — SHA-256
`a85fe6d9...a309af` and `6520052...f36b74` respectively), this stock WBS05 image shares its Wi-Fi
and Bluetooth radio firmware byte-for-byte with that WBS04 image; only the `application` and
`bootloader` sections differ between the two models/versions (**observed** fact from the dedup;
**inferred**: WBS04 and WBS05 share the same Wi-Fi/BT radio module and firmware revision, at least
for these two captured versions).

## Open items

- The exact semantic name DexaFix's own code gives offset `0x0C` is not spelled out as a named
  field in `legacy.go` (it is read only implicitly through the section table); this report notes
  it only by its observed value (**unknown** official name, **observed** value `0x84`, equal to
  the application section's start offset).
- `legacy.go`'s `p.ExpansionAt`/`p.RuntimeVersion`/`p.FlashLimit`/`p.StackPointer` are recipe
  constants read from `pkg/yow/recipe` for model `WBS05`; this report did not re-derive them from
  first principles (out of scope — they are inputs to the checker, not bytes of this image), but
  the successful `known_stock` classification is proof they match this file.
