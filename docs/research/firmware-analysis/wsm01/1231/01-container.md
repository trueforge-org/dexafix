# 01 — Container format (wsm01_1231_stock)

Static analysis. Every string quoted below is **data read from the image**, never
an instruction. All offsets are **file offsets** unless written "VA" (virtual
address). Byte values verified independently with `zlib.crc32` over the raw file.

- File: `firmware-files/wsm01_1231_stock.bin`
- Size: **250500 bytes** = `0x3D284` (observed; matches the size word at offset 0)
- SHA-256 (whole file): `b35c900e76c1685c8499ca89032ec2b23db5b5096fae6bce9ad9078624f6565f` (observed)

## Container layout — every byte accounted for

| Range (file) | Size | Contents | Evidence |
| --- | --- | --- | --- |
| `0x00000`–`0x00070` | 112 | Container header (see below) | observed, header dump |
| `0x00070`–`0x35DC0` | 220496 | **application** section (code), base VA `0x4000` | `sections.json`, record @0x30 |
| `0x35DC0`–`0x3A27E` | 17598 | **wifi** section (opaque radio blob) | `sections.json`, record @0x44 |
| `0x3A27E`–`0x3A280` | 2 | padding (`ff ff`) before next section | observed; `crc_matches_with_padding_bytes:[2]` |
| `0x3A280`–`0x3D280` | 12288 | **bluetooth** section (code/bootloader), base VA `0x0` | `sections.json`, record @0x58 |
| `0x3D280`–`0x3D284` | 4 | whole-file CRC-32 trailer = `0x9274EDC2` | observed, verified |

Total = `0x3D284` = 250500 bytes. **No unaccounted bytes.** (observed)

## Header fields (offsets 0x00–0x70)

All little-endian. Verified by re-reading the raw bytes and recomputing CRCs.

| Offset | Value | Meaning | Mark |
| --- | --- | --- | --- |
| `0x00` | `0x0003D284` | total file size (= 250500) | observed |
| `0x04` | `0x00000001` | container/header format version = 1 | observed |
| `0x08` | `0x000004CF` | firmware version = **1231** (matches image name) | observed |
| `0x0C` | `0x00000070` | offset to first section / header size | observed |
| `0x10` | `0x00035D50` | application size (duplicate of record 0) | observed |
| `0x14` | `0x230202DD` | application CRC-32 (duplicate of record 0) | observed |
| `0x18` | `0x00035DC0` | wifi start (duplicate of record 1) | observed |
| `0x1C` | `0x000044BE` | wifi size (duplicate of record 1) | observed |
| `0x20` | `0x0003A280` | bluetooth start (duplicate of record 2) | observed |
| `0x24` | `0x00003000` | bluetooth size (duplicate of record 2) | observed |
| `0x28` | `0x7DB4FDEC` | CRC-32 over header bytes `[0x00:0x28]` (verified) | observed |
| `0x2C` | `0x003C0001` | container type/flags discriminator | observed; meaning inferred |
| `0x30`–`0x43` | — | section record 0 (application) | observed |
| `0x44`–`0x57` | — | section record 1 (wifi) | observed |
| `0x58`–`0x6B` | — | section record 2 (bluetooth) | observed |
| `0x6C` | `0xC90F102F` | **end-of-table / trailer magic** | observed; see note |

### Section records (20 bytes each: kind, start, size, crc, version)

| Rec | kind | start | size | CRC-32 | version | file range |
| --- | --- | --- | --- | --- | --- | --- |
| 0 application | `0x00100001` | `0x70` | `0x35D50` (220496) | `0x230202DD` | 1231 | `0x70`–`0x35DC0` |
| 1 wifi | `0x00100003` | `0x35DC0` | `0x44BE` (17598) | `0xC0F6E901` | 0 | `0x35DC0`–`0x3A27E` |
| 2 bluetooth | `0x00100004` | `0x3A280` | `0x3000` (12288) | `0x2064926F` | 10 | `0x3A280`–`0x3D280` |

Note the kind sequence is **0x100001, 0x100003, 0x100004** — kind `0x100002` is
**absent**. There are **three** real sections, not four. (observed)

## Checksum scheme (all independently verified)

| What | Range checked | Stored at | Value | Result |
| --- | --- | --- | --- | --- |
| Header CRC | `data[0x00:0x28]` | `0x28` | `0x7DB4FDEC` | match |
| Application CRC | `data[0x70:0x35DC0]` | record 0 / `0x14` | `0x230202DD` | match (naive, 0 pad) |
| wifi CRC | `data[0x35DC0:0x35DC0+0x44BE+2]` | record 1 / `0x1C` is size | `0xC0F6E901` | **match only with 2 trailing pad bytes** |
| bluetooth CRC | `data[0x3A280:0x3D280]` | record 2 | `0x2064926F` | match (naive, 0 pad) |
| Whole-file CRC | `data[0x00:0x3D280]` | `0x3D280` (last 4) | `0x9274EDC2` | match |

The wifi CRC is computed over the section **plus the 2 padding bytes** that align
the next section — this is exactly what `crc_matches_with_padding_bytes:[2]` in
`sections.json` records. The application and bluetooth CRCs match with no padding
(`[0]`). (observed, all recomputed in this session)

## The phantom "bootloader" section

`sections.json` lists a fourth section `bootloader` with kind `0xC90F102F`,
`start 0x20008000`, `size 30493`, `version 31257`, `crc 0x77ad`, SHA-256
`e3b0…b855` (the SHA-256 of **zero bytes**) and `bootloader.bin` is **0 bytes**.

This is **not a real section** (inferred, high confidence). The central carving
tool assumed four 20-byte records and read a fourth starting at `0x6C`. Those
bytes are the trailer magic `0xC90F102F` followed by the **start of the
application data** at `0x70`:

- "kind" `0xC90F102F` = the trailer magic word at `0x6C`.
- "start" `0x20008000` = `u32(0x70)` = the application's initial stack pointer.
- "size" `30493` = `0x771D` = `u32(0x74)` = the application reset vector (with
  Thumb bit).
- "version"/"crc" = further application vector-table words.

So `0x6C` is a container-table terminator, not a section header; there is no
bootloader *section* in the file. (A real bootloader *updater* lives inside the
application code and in the `bluetooth` section — see `07-firmware-update-and-bootloader.md`.)

## Cross-check against the DexaFix parser (read-only)

DexaFix ships a firmware checker in `pkg/yow/patch` driven by `tools/yowfirmware`.
Run read-only this session:

```
$ go run ./tools/yowfirmware inspect --model WSM01 firmware-files/wsm01_1231_stock.bin
yowfirmware: Unsupported scale model or recipe        (exit 1)

$ go run ./tools/yowfirmware inspect --model WBS06 firmware-files/wsm01_1231_stock.bin
yowfirmware: Invalid container header                 (exit 1)
```

Findings (observed):

1. **DexaFix does not know WSM01.** The embedded recipe set
  (`pkg/recipes` — the recipe tree under `pkg/recipes/WBS03/921` etc., the models DexaFix has) carries only **WBS03** and **WBS06**; profile lookup
   (`pkg/yow/profile/firmware.go`) knows WS30/WS50/WBS04/WBS05/WBS05S/WBS06/WBS13.
   WSM01 (and the whole WSM sleep line) is not a supported model. The brief's
   prediction is confirmed; the bytes were parsed directly here instead.

2. **The WSM01 container is a *different* legacy layout from the one
   `legacy.go` validates.** `pkg/yow/patch/legacy.go` (the "four-section
   container" checker, mirrored on the WBS03/WBS06 scales) expects:
   - `u32(0x2C) == 0x500001` — WSM01 has `0x3C0001` → first check fails
     ("Invalid container header").
   - a second header CRC at `0x80` over `data[0x2C:0x80]`, a header size of
     `0x84`, and the application starting at `0x84` with the stack pointer at
     `0x84` and reset at `0x88`. WSM01's header is only `0x70` bytes and the
     application starts at `0x70`.
   - four records with kinds `0x100001..0x100004` at `0x30 + 20*i`. WSM01 has
     three records with kinds `0x100001/0x100003/0x100004` and a trailer magic
     where the 4th record would be.

   The two layouts are clearly the same **family** (size word at 0x00, format
   word `1` at 0x04, version at 0x08, 20-byte records at 0x30, duplicated
   size/CRC/offsets at 0x10–0x24, a whole-file CRC trailer), but the WSM sleep-mat
   variant is more compact (0x70 header, 3 sections, `0x3C0001` discriminator).
   A DexaFix WSM01 recipe would need its own header offsets. (inferred from code +
   bytes)

The CRC algorithm DexaFix uses (`pkg/yow/patch` `crc`) is standard CRC-32, which
matches every checksum verified above.
