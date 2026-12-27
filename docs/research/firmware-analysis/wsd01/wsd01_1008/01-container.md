# 01 — Container byte map (fpkg)

All offsets are **observed** from the image bytes
(`firmware-files/wsd01_1008_stock.bin`, 21,713,072 bytes) and reconciled
against the decompiled `libfpkg.so` parser
(`elf-decompiled/libfpkg.so/functions/`).

## Overall layout

```text
0x00000000  +----------------------------------+
            | fpkg header prefix (28 bytes)    |  magic, product, type, version,
            |                                  |  size, checksum+signature meta
0x0000001C  +----------------------------------+
            | UBIFS filesystem (bare, no UBI)  |  LEB/erase-block 0x1F000 (126976)
            | contains the whole rootfs,       |  min-io 2048, lzo, format v4
            | including uImage + both DTBs     |  superblock magic 31 18 10 06
            |                                  |  recurs at 0x1C + k*0x1F000
0x014B501C  +----------------------------------+  (0x1C + firmware_size)
            | 0xFF erase-block padding ...     |
0x014B4F9C  +----------------------------------+  (EOF - 148)
            | SHA-1 digest (20 bytes)          |  checksum over the payload
0x014B4FB0  +----------------------------------+  (EOF - 128)
            | RSA signature (128 bytes)        |  RSA-1024 over the SHA-1 digest
0x014B5030  +----------------------------------+  EOF (21,713,072)
```

This replaces the earlier draft's "fpkg → device tree → uImage → JFFS2" map,
which was an artifact of a raw signature scan: those `devicetree_dtb`/`uImage`
hits are **files stored inside the UBIFS rootfs**
(`extracted/rootfs/uImage`, `withings-wsd01a.dtb`, `withings-wsd01b.dtb`), not
top-level container members, and the `squashfs`/extra-`fpkg`/`ubi_vol`
signature hits were false positives inside the compressed UBIFS payload. The
filesystem is **UBIFS**, not JFFS2.

## fpkg header (offset 0x00, 28 bytes)

Observed prefix bytes:
`66706b67 04 57534400 01 f0030000 00504b01 01 14000000 01 80000000`

Parsed byte-by-byte (field offsets confirmed against the streaming parser in
`fpkg_read` @ `0x1131c`, which reads magic, a length-prefixed product name, and
then the type/version/size and checksum/signature descriptors in order):

| Offset | Len | Bytes | Field | Value |
| --- | --- | --- | --- | --- |
| 0x00 | 4 | `66 70 6b 67` | magic | ASCII `"fpkg"` |
| 0x04 | 1 | `04` | product_name_len | 4 |
| 0x05 | 4 | `57 53 44 00` | product_name | `"WSD\0"` (matches `withings,wsd01`) |
| 0x09 | 1 | `01` | firmware_type | 1 (courk: `firmware_type = 1`) |
| 0x0a | 4 | `f0 03 00 00` | firmware_version | `0x3f0` = **1008** (LE) |
| 0x0e | 4 | `00 50 4b 01` | firmware_size | `0x014B5000` = **21,712,896** (LE) |
| 0x12 | 1 | `01` | checksum_type | 1 (= SHA-1) |
| 0x13 | 4 | `14 00 00 00` | checksum_size | **20** (SHA-1 digest length) |
| 0x17 | 1 | `01` | signature_type | 1 (= RSA) |
| 0x18 | 4 | `80 00 00 00` | signature_size | **128** (RSA-1024 signature) |
| 0x1c | — | `31 18 10 06` | (UBIFS payload begins) | UBIFS superblock magic |

`firmware_size` = 21,712,896 = (file size) − (28-byte prefix) − (148-byte
trailer) = the exact length of the UBIFS payload. The earlier draft read bytes
`0x0f`–`0x12` (`50 4b 01 01`) as a ZIP-like `PK\x01\x01` record; that was wrong
— those bytes are the little-endian middle of the `firmware_size` value
(`00 50 4b 01` = `0x014B5000`) plus the `checksum_type` tag.

## Signature / checksum trailer (last 148 bytes)

Observed: the last 148 bytes of the file are a 20-byte SHA-1 digest followed
by a 128-byte RSA signature (both high-entropy; the bytes immediately before
are `0xFF` UBIFS erase-block padding). Hashes of the trailer bytes (never the
values):

| Item | Length | SHA-256 of the bytes |
| --- | --- | --- |
| SHA-1 digest | 20 | `4be96e9b9433903fd8ad43278c26a630ff18ef4e32d46b56041991c0644775d2` |
| RSA signature | 128 | `784cd078e09cccdd93f0dd688b7e8d91b8b27f83d3b19f4a3720b2786317892f` |

## How the parser confirms the layout (decompiled)

`libfpkg.so` exports `fpkg_new` (`0x11090`), `fpkg_read` (`0x1131c`),
`fpkg_read_eof` (`0x11bac`), `fpkg_read_verify_f` (`0x11dd4`), `fpkg_free`
(`0x11f2c`), `fpkg_create` (`0x10ca8`), `fpkg_type2str` (`0x11fa0`),
`fpkg_str2type` (`0x12010`) (observed, `elf-decompiled/libfpkg.so/functions/`).

- `fpkg_new` allocates a 0xB4-byte parse context and calls `SHA1_Init` on a
  `SHA_CTX` embedded at context+0x44 — i.e. the SHA-1 is computed streaming as
  bytes arrive (observed).
- `fpkg_read` is a resumable state machine keyed on a "bytes consumed" counter
  at context+0x30. It validates the 4-byte magic (`memcmp`, returns `-5` on
  mismatch with the log `"[FPKG] Parse error: magic not found"`), then reads
  the length-prefixed product string, the type/version/size fields, and the
  checksum and signature descriptors, logging each
  (`"[FPKG] product = <%s>"`, `"firmware type = %d"`,
  `"firmware version = %d"`, `"fw size = %d"`, `"digest type = %d"`). Payload
  bytes are fed to `SHA1_Update` and (if a write callback is registered) to the
  flash/extract sink (observed).
- `fpkg_read_verify_f` (`0x11dd4`): once the full image is read, opens the PEM
  key file passed by the caller, `PEM_read_RSA_PUBKEY`, then
  `RSA_verify(0x40 /* NID_sha1 */, digest@ctx+0xa4, 0x14 /* 20 */,
  signature@ctx+0x2c, sig_len@ctx+0x24, rsa)`. It logs success or
  `"[FPKG] signature verification failed"`-style text and returns `-6` on a bad
  signature (observed). This is the **on-device integrity gate**: the SHA-1
  digest alone is not trusted — the RSA signature over it is checked against
  `/etc/pubkey.pem`.

## Device trees (both decompiled with dtc)

Both `withings-wsd01a.dtb` (18,820 B) and `withings-wsd01b.dtb` (18,880 B)
parse cleanly (`extracted/withings-wsd01a.dts` / `...b.dts`). Both declare
`model = "Withings Smart Dock"`, `compatible = "withings,wsd01", "fsl,imx28"`,
`cpu = arm,arm926ej-s`. The diff between them is only pin-control cell
selection, one `fsl,pull-up` flag, and the phandle renumbering that follows —
i.e. **board-revision** variants (a hardware spin), not an A/B firmware-bank
failover scheme. See `03-kernel.md` for the peripheral list.
