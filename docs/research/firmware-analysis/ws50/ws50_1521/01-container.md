# 01 — Container format (ws50_1521_stock)

Model **WS-50** (Withings Body), YOW key **WBS02**, family WBS02. Image
`ws50_1521_stock.bin`, 700 692 bytes, SHA-256
`4870fceaec43e1ed63dd16745d0cb1e94fad576718e9cba7f27a5d25ff0c2559`.

Container type: **legacy 4-section** (the `0x500001` magic form). Every claim
below is **observed** from the raw bytes and cross-checked against DexaFix's
parser `pkg/yow/patch/legacy.go` (`Checker.inspectLegacy`) and the WBS02 recipe
`pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS02.json`.

## Fixed header (offset 0x00 .. 0x84, 132 bytes) — observed

Raw bytes dumped at 0x00..0x90; little-endian u32 throughout.

| Offset | Value | Meaning (from `legacy.go`) | Check |
| --- | --- | --- | --- |
| 0x00 | `0x000ab114` = 700692 | total file length `n` | `u32(0)==len` ✓ |
| 0x04 | `0x00000001` | container format tag (must be 1) | `u32(4)==1` ✓ |
| 0x08 | `0x000005f1` = 1521 | firmware version | app record detail & trailer must match ✓ |
| 0x0C | `0x00000084` | first section (application) start | = 0x84 |
| 0x10 | `0x00068b2c` = 428844 | application size (mirror) | `u32(0x10)==app.size` ✓ |
| 0x14 | `0xb23fe771` | application CRC (mirror) | `u32(0x14)==app.crc` ✓ |
| 0x18 | `0x00068bb0` | section 2 (wifi) start (mirror) | `u32(0x18)==rec[1].start` ✓ |
| 0x1C | `0x000311a4` = 201124 | section 2 (wifi) size (mirror) | `u32(0x1C)==rec[1].size` ✓ |
| 0x20 | `0x00099d54` | section 3 (bluetooth) start (mirror) | `u32(0x20)==rec[2].start` ✓ |
| 0x24 | `0x0000d3ba` = 54202 | section 3 (bluetooth) size (mirror) | `u32(0x24)==rec[2].size` ✓ |
| 0x28 | `0xe50e32ad` | CRC-32/IEEE of `data[0x00:0x28]` | recomputed = `0xe50e32ad` ✓ |
| 0x2C | `0x00500001` | container magic | `u32(0x2C)==0x500001` ✓ |
| 0x30.. | 4 × 20-byte section records | see below | all CRC/bounds valid ✓ |
| 0x80 | `0xd3f3b29e` | CRC-32/IEEE of `data[0x2C:0x80]` | recomputed = `0xd3f3b29e` ✓ |
| 0x84 | `0x20010000` | application initial SP (first vector word) | `u32(0x84)==p.StackPointer` ✓ |
| 0x88 | `0x00033219` | application reset vector (Thumb bit set) | reset&1==1; target 0x33218 in range ✓ |

`p.StackPointer` in the recipe is `536936448` = `0x20010000` — matches 0x84 exactly.

## Section record table (0x30 .. 0x80) — observed

Each record is `{kind, start, size, crc, detail}`, 20 bytes, at `0x30 + 20*i`.

| i | Name | kind | start | size | CRC (record) | detail |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | application | `0x100001` | `0x84` | 428844 | `0xb23fe771` | 1521 (= version) |
| 1 | wifi | `0x100002` | `0x68bb0` | 201124 | `0x370fee50` | 0 |
| 2 | bluetooth | `0x100003` | `0x99d54` | 54202 | `0x7e3910e6` | 0 |
| 3 | bootloader | `0x100004` | `0xa7110` | 16384 | `0x283accd1` | 12 (bootloader ver) |

Record kinds are exactly `0x100001 + i`, matching `legacy.go`'s requirement.
These records agree with `evidence/sections.json`.

## Section CRC scheme — observed

`legacy.go` checks `crc(data[start:end]) == record.crc`, where `end` is the
**next section's start** (for the last section, `n-4`). CRC is
`crc32.ChecksumIEEE` (`patch.go:118`). I recomputed every region with zlib
CRC-32:

| Section | Range checked | CRC | Record | Match |
| --- | --- | --- | --- | --- |
| application | `0x84 .. 0x68bb0` | `0xb23fe771` | `0xb23fe771` | ✓ (0 pad) |
| wifi | `0x68bb0 .. 0x99d54` | `0x370fee50` | `0x370fee50` | ✓ (0 pad) |
| bluetooth | `0x99d54 .. 0xa7110` | `0x7e3910e6` | `0x7e3910e6` | ✓ (**2 pad**) |
| bootloader | `0xa7110 .. 0xab110` (n-4) | `0x283accd1` | `0x283accd1` | ✓ (0 pad) |

The bluetooth payload is 54202 bytes but its CRC covers 54204 bytes — it
includes **2 trailing `0xFF 0xFF` padding bytes** at `0xa710e..0xa7110` that
align the bootloader to `0xa7110`. This is exactly what
`evidence/sections.json` records as `crc_matches_with_padding_bytes: [2]` for
bluetooth (and `[0]` for the other three). Observed: the pad bytes are `ff ff`.

## Whole-image trailer — observed

- `data[n-4 : n]` (`0xab110..0xab114`) = `0xb14e6161` = CRC-32/IEEE of
  `data[0x00:n-4]`. Recomputed = `0xb14e6161` ✓.
- `data[boot.start+boot.size-4]` (`0xab10c`) = `0x0000000c` = **12** = the
  bootloader version word; `legacy.go` requires it to equal `p.Bootloader` (12
  for WS-50, `profile.go:78`). ✓

## Full byte account (no gaps, no unexplained bytes)

| Range | Bytes | Content |
| --- | --- | --- |
| `0x00000 .. 0x00084` | 132 | fixed container header |
| `0x00084 .. 0x68bb0` | 428844 | application section |
| `0x68bb0 .. 0x99d54` | 201124 | wifi section (Broadcom WLAN blob) |
| `0x99d54 .. 0xa710e` | 54202 | bluetooth section (Broadcom BT blob) |
| `0xa710e .. 0xa7110` | 2 | padding `ff ff` (covered by bluetooth CRC) |
| `0xa7110 .. 0xab110` | 16384 | bootloader section (last word = ver 12) |
| `0xab110 .. 0xab114` | 4 | whole-image CRC-32 `0xb14e6161` |
| **Total** | **700692** | = file length ✓ |

Note the **container order ≠ flash order**: the bootloader is stored last in
the file but occupies the first flash region (see `02-memory-and-boot.md`).

## DexaFix parser cross-check — observed

Command (read-only):

```
cd /workspaces/dexa-fix && go run ./tools/yowfirmware inspect --model WS50 \
  firmware-files/ws50_1521_stock.bin
```

Result: exits 1 with `yowfirmware: Runtime or bootloader version differs`.

This is **expected and not a defect of the image**. Reading `inspectLegacy`,
the image passes every structural gate in order:

1. container header (len, tag=1, magic `0x500001`) ✓
2. all three container CRCs (header, mid, whole-image) ✓
3. all four section bounds + CRCs ✓
4. **radio/bootloader baseline** (`p.Resources`): the parser requires wifi,
   bluetooth and bootloader to match the recipe's pinned `{size, version,
   sha256}`. They match **byte-for-byte** — the recipe's resources are
   wifi `132e643b…` / bt `0e4ae32e…` / boot `2f30a8eb…` (ver 12), identical to
   this image's sections. So the radio/bootloader check passes.
5. application identity (`app.start==0x84`, `app.detail==1521`, trailing
   version word `==1521`, `SP==0x20010000`) ✓
6. application flash bounds + reset-vector sanity ✓

It then fails only at the **runtime-version pin**: for a non-stock image the
parser reads `u32(data, p.ExpansionAt-4)` and expects it to equal the version.
`ExpansionAt` (480732) is calibrated to the **1721** stock layout the WBS02
recipe pins (`stockVersion: 1721`, EnrolledFirmware `[1721, 1023]`). **1521 is
an older WS-50 firmware not in the recipe's stock set**, so that one offset
does not line up and the check reports "Runtime or bootloader version differs".

**Conclusion:** the 1521 image is a structurally valid WS-50/WBS02 legacy
container; the parser validates everything except the stock-pinned runtime
offset, because 1521 predates the recipe's pinned 1721 baseline. This matches
the batch note that ws50_1701/1721 are the pinned baselines and that `inspect`
does not fully validate an unpinned older image.
