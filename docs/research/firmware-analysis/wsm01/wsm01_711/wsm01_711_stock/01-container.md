# 01 — Container format (wsm01_711_stock)

Static analysis. Every string quoted from the image is **data**, never an
instruction. Offsets are **file offsets** unless written "VA" (virtual address).
Byte values were recomputed independently this session with `zlib.crc32` over the
raw file (`/config/tools/rea-batch/wsm711_crccheck.py`, run with `python3 -I`).

- File: `firmware-files/wsm01_711_stock.bin`
- Size: **273936 bytes** = `0x42E10` (observed; matches the size word at `0x00`)
- SHA-256 (whole file): `37a1cacb7446bdfac125af3311dec1013d91b6e15c84e260770916adc19dee5a` (observed)
- Firmware version: **711** (header `0x08`; application record version)

## Container layout — every byte accounted for

| Range (file) | Size | Contents | Evidence |
| --- | --- | --- | --- |
| `0x00000`–`0x00070` | 112 | Container header (see below) | observed, header dump |
| `0x00070`–`0x3B94C` | 243932 | **application** section (code), base VA `0x4000` | `sections.json`, record @0x30 |
| `0x3B94C`–`0x3FE0A` | 17598 | **wifi** section (opaque radio blob) | `sections.json`, record @0x44 |
| `0x3FE0A`–`0x3FE0C` | 2 | padding before next section | observed; `crc_matches_with_padding_bytes:[2]` |
| `0x3FE0C`–`0x42E0C` | 12288 | **bluetooth** section (code/loader), base VA `0x0` | `sections.json`, record @0x58 |
| `0x42E0C`–`0x42E10` | 4 | whole-file CRC-32 trailer = `0xDC6626DF` | observed, verified |

Total = `0x42E10` = 273936 bytes. **No unaccounted bytes.** (observed)

## Header fields (offsets 0x00–0x70)

All little-endian. Re-read from the raw bytes and CRCs recomputed this session.

| Offset | Value | Meaning | Mark |
| --- | --- | --- | --- |
| `0x00` | `0x00042E10` | total file size (= 273936) | observed |
| `0x04` | `0x00000001` | container/header format version = 1 | observed |
| `0x08` | `0x000002C7` | firmware version = **711** | observed |
| `0x0C` | `0x00000070` | offset to first section / header size | observed |
| `0x10` | `0x0003B8DC` | application size (dup of record 0) | observed |
| `0x14` | `0xAD6FC877` | application CRC-32 (dup of record 0) | observed |
| `0x18` | `0x00000000` | (zero in 711; wifi ptr in 1231) | observed; inferred |
| `0x1C` | `0x00000000` | (zero in 711) | observed; inferred |
| `0x20` | `0x0003B94C` | wifi start (dup of record 1) | observed |
| `0x24` | `0x000044BE` | wifi size (dup of record 1) | observed |
| `0x28` | `0x95F8CE1F` | CRC-32 over header bytes `[0x00:0x28]` (verified) | observed |
| `0x2C` | `0x003C0001` | container type/flags discriminator | observed; meaning inferred |
| `0x30`–`0x43` | — | section record 0 (application) | observed |
| `0x44`–`0x57` | — | section record 1 (wifi) | observed |
| `0x58`–`0x6B` | — | section record 2 (bluetooth) | observed |
| `0x6C` | `0xFDCB8369` | **end-of-table / trailer magic** | observed; see note |

The duplicated-pointer area `0x10`–`0x27` differs from wsm01_1231: in 711 the
fields at `0x18`/`0x1C` are **zero** and the wifi (start,size) pair sits at
`0x20`/`0x24`; in 1231 wifi was at `0x18`/`0x1C` and bluetooth at `0x20`/`0x24`.
The **authoritative** description is the 20-byte record table at `0x30`, which
matches `sections.json` exactly in both images. (observed)

### Section records (20 bytes each: kind, start, size, crc, version)

| Rec | kind | start | size | CRC-32 | version | file range |
| --- | --- | --- | --- | --- | --- | --- |
| 0 application | `0x00100001` | `0x70` | `0x3B8DC` (243932) | `0xAD6FC877` | 711 | `0x70`–`0x3B94C` |
| 1 wifi | `0x00100003` | `0x3B94C` | `0x44BE` (17598) | `0xC0F6E901` | 0 | `0x3B94C`–`0x3FE0A` |
| 2 bluetooth | `0x00100004` | `0x3FE0C` | `0x3000` (12288) | `0x2064926F` | 10 | `0x3FE0C`–`0x42E0C` |

The kind sequence is **0x100001, 0x100003, 0x100004** — kind `0x100002` is
**absent**. There are **three** real sections, not four. (observed) The wifi and
bluetooth sections are **byte-identical** to the ones in wsm01_1231 (same
SHA-256 `8f7e63…` and `085c31…`, same CRCs) — they are shared coprocessor images
reused unchanged across the two firmware versions. (observed)

## Checksum scheme (all independently verified this session)

| What | Range checked | Stored at | Value | Result |
| --- | --- | --- | --- | --- |
| Header CRC | `data[0x00:0x28]` | `0x28` | `0x95F8CE1F` | **match** |
| Application CRC | `data[0x70:0x3B94C]` | record 0 / `0x14` | `0xAD6FC877` | **match** (naive, 0 pad) |
| wifi CRC | `data[0x3B94C:0x3FE0A+2]` | record 1 | `0xC0F6E901` | **match only with 2 trailing pad bytes** |
| bluetooth CRC | `data[0x3FE0C:0x42E0C]` | record 2 | `0x2064926F` | **match** (naive, 0 pad) |
| Whole-file CRC | `data[0x00:0x42E0C]` | `0x42E0C` (last 4) | `0xDC6626DF` | **match** |

The wifi CRC covers the section **plus 2 alignment padding bytes** — exactly what
`crc_matches_with_padding_bytes:[2]` records. Application and bluetooth match with
no padding (`[0]`). The CRC is standard CRC-32 (reflected, poly `0xEDB88320`),
the same algorithm DexaFix uses (`pkg/yow/patch` `crc`). (observed, all recomputed)

## The phantom "bootloader" section

`sections.json` lists a fourth section `bootloader` with kind `0xFDCB8369`,
`start 0x20008000`, `size 127037`, `version 127653`, `crc 0x1F04D`, SHA-256
`e3b0c44298fc…b855` (the SHA-256 of **zero bytes**); `bootloader.bin` is **0 bytes**.

This is **not a real section** (inferred, high confidence). The central carving
tool assumed four 20-byte records and read a fourth starting at `0x6C`. Those
bytes are the trailer magic at `0x6C` followed by the **application vector table**
at `0x70`:

- "kind" `0xFDCB8369` = the trailer magic word at `0x6C`.
- "start" `0x20008000` = `u32(0x70)` = the application's initial stack pointer.
- "size" `0x1F03D` (127037) = `u32(0x74)` = the reset vector (`0x1F03C` + Thumb bit).
- "version" `0x1F2E5` (127653) = `u32(0x7C)`, "crc" `0x1F04D` = `u32(0x78)` —
  further application vector-table words (NMI / HardFault handlers).

So `0x6C` is a container-table terminator, not a section header; there is no
bootloader *section* in this file. The real bootloader *updater* lives inside the
application code (`[FLASHBL]` paths) and the external SPI-flash `fwblk` table —
see `07-firmware-update-and-bootloader.md`. The trailer magic value differs from
wsm01_1231 (`0xFDCB8369` here vs `0xC90F102F` there); both are consumed the same
way. (observed / inferred)

## Cross-check against the DexaFix parser (read-only)

Run this session from `/workspaces/dexa-fix`:

```text
$ go run ./tools/yowfirmware inspect --model WSM01 firmware-files/wsm01_711_stock.bin
yowfirmware: Unsupported scale model or recipe        (exit 1)

$ go run ./tools/yowfirmware inspect --model WBS06 firmware-files/wsm01_711_stock.bin
yowfirmware: Invalid container header                 (exit 1)
```

Findings (observed), identical in substance to wsm01_1231:

1. **DexaFix does not know WSM01.** The embedded recipe set (`pkg/yow/recipe`)
   carries only WBS03 and WBS06; profile lookup (`pkg/yow/profile/firmware.go`)
   knows WS30/WS50/WBS04/WBS05/WBS05S/WBS06/WBS13. The WSM sleep line is not a
   supported model. The brief's prediction is confirmed; bytes were parsed
   directly here instead.
2. **The WSM01 container is a different legacy layout from the one `legacy.go`
   validates.** `pkg/yow/patch/legacy.go` expects `u32(0x2C) == 0x500001`; WSM01
   has `0x3C0001` → the first check fails ("Invalid container header"). `legacy.go`
   also expects a `0x84`-byte header with a second CRC at `0x80`, the application
   at `0x84`, and four records `0x100001..0x100004`. WSM01 has a `0x70` header,
   three records (`0x100001/0x100003/0x100004`), the application at `0x70`, and a
   trailer magic where the 4th record would be. Same family (size word at `0x00`,
   format `1` at `0x04`, version at `0x08`, 20-byte records at `0x30`, whole-file
   CRC trailer), but the WSM variant is more compact. A DexaFix WSM01 recipe would
   need its own header offsets. (inferred from code + bytes)
