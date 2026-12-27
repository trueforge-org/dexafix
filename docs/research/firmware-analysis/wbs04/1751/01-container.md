# 01 — Container format and byte map

All offsets are file offsets into `wbs04_1751_stock.bin` (902512 bytes =
0xDC570). Every field below is **observed** from the raw bytes and cross-checked
against DexaFix's parser `pkg/yow/patch/legacy.go` (`inspectLegacy`). Values are
little-endian u32 unless noted.

## Fixed header (0x00 – 0x83)

The image is a **legacy 4-section container**. The header has a summary block, a
magic word, a four-record section table and three CRC-32 guards.

### Summary block (0x00 – 0x27)

| Offset | Bytes | u32 | Meaning | Parser check |
| --- | --- | --- | --- | --- |
| 0x00 | `70 c5 0d 00` | 0x000DC570 | **file length** = 902512 | `u32(data,0)==len(data)` |
| 0x04 | `01 00 00 00` | 1 | format tag | `u32(data,4)==1` |
| 0x08 | `d7 06 00 00` | 0x6D7 = **1751** | application/firmware version | `u32(data,8)` → version |
| 0x0C | `84 00 00 00` | 0x84 | application start | mirrors record[0].start |
| 0x10 | `c8 b3 07 00` | 0x7B3C8 = 504776 | application size | `u32(data,0x10)==app.size` |
| 0x14 | `ae 46 42 99` | 0x994246AE | application CRC-32 | `u32(data,0x14)==app.crc` |
| 0x18 | `4c b4 07 00` | 0x7B44C | wifi start | `==records[1].start` |
| 0x1C | `1d 8d 05 00` | 0x58D1D = 363805 | wifi size | `==records[1].size` |
| 0x20 | `6c 41 0d 00` | 0xD416C | bluetooth start | `==records[2].start` |
| 0x24 | `fd 43 00 00` | 0x43FD = 17405 | bluetooth size | `==records[2].size` |

### Header CRC + magic (0x28 – 0x2F)

| Offset | Bytes | u32 | Meaning | Parser check |
| --- | --- | --- | --- | --- |
| 0x28 | `0c 77 2e c3` | 0xC32E770C | **CRC-32 of bytes 0x00–0x27** | `u32(data,0x28)==crc(data[:0x28])` |
| 0x2C | `01 00 50 00` | 0x00500001 | **container magic** | `u32(data,0x2C)==0x500001` |

### Section record table (0x30 – 0x7F)

Four 20-byte records at `0x30 + 20*i`: `{kind, start, size, crc, detail}`
(`legacy.go` lines 33–35). The parser requires `kind == 0x100001 + i`.

| i | Record @ | kind | start | size | CRC-32 | detail (version) |
| --- | --- | --- | --- | --- | --- | --- |
| 0 application | 0x30 | 0x100001 | 0x84 | 0x7B3C8 (504776) | 0x994246AE | 0x6D7 = **1751** |
| 1 wifi | 0x44 | 0x100002 | 0x7B44C | 0x58D1D (363805) | 0x8DC2465E | 0 |
| 2 bluetooth | 0x58 | 0x100003 | 0xD416C | 0x43FD (17405) | 0x24C1D05F | 0 |
| 3 bootloader | 0x6C | 0x100004 | 0xD856C | 0x4000 (16384) | 0x24954E19 | 0x0B = **11** |

### Record-table CRC (0x80 – 0x83)

| Offset | Bytes | u32 | Meaning | Parser check |
| --- | --- | --- | --- | --- |
| 0x80 | `ab 98 26 d0` | 0xD02698AB | **CRC-32 of bytes 0x2C–0x7F** | `u32(data,0x80)==crc(data[0x2C:0x80])` |

## Section payloads

| Section | Payload range | Size | Inter-section gap | Gap bytes |
| --- | --- | --- | --- | --- |
| application | 0x84 – 0x7B44C | 504776 | none (abuts wifi) | — |
| wifi | 0x7B44C – 0xD4169 | 363805 | 0xD4169 – 0xD416C | `ff ff ff` (observed) |
| bluetooth | 0xD416C – 0xD8569 | 17405 | 0xD8569 – 0xD856C | `ff ff ff` (observed) |
| bootloader | 0xD856C – 0xDC56C | 16384 | none (abuts trailer) | — |

The 3-byte gaps are `0xFF` — flash-erase padding, so each radio/bootloader payload
starts 4-byte aligned. **This is the whole reason `sections.json` reports
`crc_matches_with_padding_bytes: [3]` for wifi and bluetooth** (see next section).

## Trailer (0xDC568 – 0xDC56F)

| Offset | Bytes | u32 | Meaning | Parser check |
| --- | --- | --- | --- | --- |
| 0xDC568 | `0b 00 00 00` | 11 | last word of bootloader = **bootloader version** | `u32(boot.start+boot.size-4)==p.Bootloader` |
| 0xDC56C | `d4 fd b8 d9` | 0xD9B8FDD4 | **CRC-32 of bytes 0x00 – 0xDC56B** (whole file minus trailer) | `u32(data,n-4)==crc(data[:n-4])` |

### Byte accounting (every byte of 902512)

```text
0x00000 – 0x00083   132 B   fixed header (summary + magic + 4 records + 2 CRCs)
0x00084 – 0x7B44B   504776  application payload  (CRC 0x994246AE)
0x7B44C – 0xD4168   363805  wifi payload         (CRC 0x8DC2465E)
0xD4169 – 0xD416B   3       0xFF padding
0xD416C – 0xD8568   17405   bluetooth payload    (CRC 0x24C1D05F)
0xD8569 – 0xD856B   3       0xFF padding
0xD856C – 0xDC567   16380   bootloader payload (minus its last word)
0xDC568 – 0xDC56B   4       bootloader version word (11) — part of bootloader CRC range
0xDC56C – 0xDC56F   4       whole-file CRC-32 trailer (0xD9B8FDD4)
                    ------
                    902512  = file length at 0x00  ✓ (no unaccounted bytes)
```

## Section CRC scheme (the important detail)

A **naive CRC-32 over exactly `size` bytes does not match** for wifi and
bluetooth. `legacy.go` lines 37–44 compute each section's CRC over
`data[start : end]`, where `end` is the **next section's `start`** (or `n-4` for
the last section) — i.e. **including the 0xFF padding bytes**:

- application: `crc(data[0x84 : 0x7B44C])` — 504776 bytes, **0 padding** → matches size.
- wifi: `crc(data[0x7B44C : 0xD416C])` — 363805 + **3 padding** bytes.
- bluetooth: `crc(data[0xD416C : 0xD856C])` — 17405 + **3 padding** bytes.
- bootloader: `crc(data[0xD856C : 0xDC56C])` — 16384 bytes, **0 padding** (ends at `n-4`).

This exactly explains `crc_matches_with_padding_bytes` = application `[0]`, wifi
`[3]`, bluetooth `[3]`, bootloader `[0]` in `evidence/sections.json`. All four
section CRC-32s and all three container CRC-32s **verify** (observed).

## Cross-check against DexaFix's parser

Command (read-only):

```bash
cd /workspaces/dexa-fix
go run ./tools/yowfirmware inspect --model WBS04 firmware-files/wbs04_1751_stock.bin
```

Result (observed): exit 1, `yowfirmware: Radio/bootloader differs from model
baseline`.

This is **expected** and is itself a finding. The container header, magic, all
CRCs, the application identity, the stack pointer and the reset vector all pass
`inspectLegacy`; the rejection happens at the **resource baseline check**
(`legacy.go` lines 50–59), which compares the three non-application sections
against the embedded WBS04 recipe
(`pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS04.json`, which
describes **v2231**):

| Resource | This v1751 image | WBS04 recipe (v2231) | Match? |
| --- | --- | --- | --- |
| wifi | 363805 B, v0, `a85fe6d9…c2a309af` | 363805 B, v0, `a85fe6d9…c2a309af` | **identical** |
| bluetooth | 17405 B, v0, `62eeee98…fd2348a64` | 35769 B, v0, `65200526…42f36b74` | **differs** |
| bootloader | 16384 B, v12-check: **v11**, `9b9c8467…b3b6b85828` | 16384 B, v12, `d7452a0a…c047d50ffc` | **differs** |

So the parser stops at bluetooth (`int(r.size)=17405 != expected 35769`). There is
no WBS04 entry in `stockProfiles` (`pkg/yow/patch/patch.go`) to accept this older
image, so it is rejected — correct behaviour for a tool that only patches the
pinned stock baseline.

Notes grounded in the recipe/parser:

- **Wi-Fi radio is unchanged** between v1751 and v2231 (identical SHA-256). The
  Broadcom WLAN blob was not re-spun for this app-version bump.
- The v1751 **Bluetooth blob is the older, smaller 17405-byte BCM4343A1 image** —
  **the very same blob** (`62eeee98…`) that `patch.go`'s `stockProfiles["WBS06"]`
  documents as the "Older BCM4343A1 Bluetooth payload" for WBS06 v551. v2231 WBS04
  carries a 35769-byte Bluetooth blob instead.
- The v1751 **bootloader is v11** vs the recipe's **v12**; byte contents differ too.

Also confirmed by the parser's later checks (all **observed** to hold):
`u32(data,0x84)==p.StackPointer` (0x20010000), reset vector at 0x88 within flash
bounds, legacy radio offsets/sizes at 0x18/0x1C/0x20/0x24 mirror the records, and
the legacy application size/CRC at 0x10/0x14 match record[0].
