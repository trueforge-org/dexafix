# 01 — The `fpkg` container

`fpkg` is Withings' signed firmware-package wrapper. The parser/producer is
`usr/lib/libfpkg.so` (65 decompiled functions in
`elf-decompiled/libfpkg.so/functions/`). The field names below are the literal
format strings inside that library (observed):

```
[FPKG] magic = <%s>          [FPKG] digest type = %d
[FPKG] product = <%s>        [FPKG] digest size = %d
[FPKG] firmware type = %d    [FPKG] sig type = %d
[FPKG] firmware version = %d [FPKG] sig len = %d
[FPKG] fw size = %d          [FPKG] firmware offset = %d
```

## Header of this image (offset 0)

First 34 bytes, observed:

```
00000000  66 70 6b 67 06 57 42 50 30 32 00 01 a8 00 00 00   fpkg.WBP02......
00000010  00 30 ea 01 01 14 00 00 00 01 80 00 00 00 31 18
00000020  10 06 ...                                          <- UBIFS at 0x1E
```

Decoded (field order from `fpkg_read@0x11b54`; semantics observed where the value
is unambiguous, otherwise inferred):

| Off | Bytes | Field | Value | Note |
| --- | --- | --- | --- | --- |
| 0x00 | `66 70 6b 67` | magic | `"fpkg"` | observed; `memcmp` against `fpkg` in `fpkg_read`; mismatch → error `0xfffffffb` |
| 0x04 | `06` | product-string length | 6 | inferred (length-prefixed string: 5 chars + NUL) |
| 0x05 | `57 42 50 30 32 00` | product | `"WBP02"` | observed |
| 0x0B | `01` | firmware type | 1 | observed (one byte at struct +0x10) |
| 0x0C | `a8 00 00 00` | firmware version | **168** (LE) | observed — matches file name and `/etc/issue` |
| 0x10 | `00 30 ea 01` | fw size | 0x01ea3000 = 32,125,440 | inferred (whole-image size, erase-block padded; file is 32,125,106) |
| 0x14 | `01 14 00 00 00 01 80 00 00 00` | type/digest/offset descriptors | — | inferred; includes digest type/size and the firmware offset |
| 0x1E | `31 18 10 06 …` | **payload (UBIFS)** | — | observed — the `firmware offset` points here |

`fpkg_type2str@0x13740` maps firmware types 1–4 to names; the recovered type
strings include **`bootloader1`** and **`bootloader2`** (and firmware). (observed)

## Digest and signature (trailer)

The 128-byte RSA signature cannot fit in the 30-byte prefix, so the digest and
signature are stored as a **trailer at EOF**, after a run of 0xFF flash padding
(observed): the last **148 bytes** are non-padding.

| Region | Offset | Length | Kind | SHA-256 of the bytes |
| --- | --- | --- | --- | --- |
| SHA-1 digest | 0x01EA2EDE (32,124,958) | 20 | package digest | `0504d19d41fda596eeb7d19f60b5cc3c39c24b0cda2cc4f7aaf91b5689d680a2` |
| RSA signature | 0x01EA2EF2 (32,124,978) | 128 | RSA-1024 signature | `11267891936945bcb670c052c74081f442cb6391093f54180a540c716a7cc435` |

Verification path (observed in `libfpkg.so`): `SHA1_Init/Update/Final` over the
package → `RSA_verify` with a public key parsed by `PEM_read_RSA_PUBKEY`. The
device's verification key is `/etc/pubkey.pem` (`-----BEGIN PUBLIC KEY-----`, RSA,
272 bytes; **kind + SHA-256 only**: `16b1c77e89d46a47827a8ff73ec0ef67f43ea27ab331797ea88145bc73543a7a`).
Messages `Signature matches !` / `Signature does not match` confirm the check.
The 128-byte signature ⇒ **1024-bit RSA**, matching the 272-byte public key.

## Whole-image byte map

The 32 MB file is **one outer `fpkg` + one UBIFS rootfs**. The other `uimage`/`fpkg`
magic hits in `evidence/signatures.json` are **regular files stored (uncompressed)
inside the UBIFS**, kept so the device can re-flash its own boot chain — not
separate partitions. Confirmed by matching sizes to rootfs files:

| Signature-map offset | Marker | ih_size | Matching rootfs file | Size | Meaning |
| --- | --- | --- | --- | --- | --- |
| 0x0 | fpkg `WBP02` | — | (the image itself) | — | outer container |
| 0x1E | UBIFS SB | — | `extracted/ubi/` | — | root filesystem (LEB 0x1F000) |
| 0x2AC52F | uImage "U-Boot 2013.10" | 343,468 | `usr/share/u-boot_wbp02-17.img` | 343,532 | U-Boot bootloader image |
| 0x60D1AF | uImage "…6.3.6" | 3,814,320 | `usr/bin/gc6500-fw.img` | 3,814,384 | GC6500 camera-SoC firmware |
| 0x18BE95E | uImage "Linux-3.14.0" | 3,364,637 | `./uImage` | 3,364,701 | Linux kernel (gzip payload) |
| 0x97CFD7 | uImage "…6.3.6" | 33,804 | (camera/MCU aux blob) | — | inferred aux image |

(`STM32_fw.bin`, 10,004 bytes, is the STM32 MCU firmware, carried for `mcud` to flash.)

`squashfs_le`/`cramfs_le`/`jffs2_node`/`lzop` hits in the map are false positives
(the UBIFS note already flags `hsqs`); the rootfs is UBIFS, not JFFS2/SquashFS.
