# 01 — Container, version and binary-set delta vs 1008

All offsets/values are **observed** from the image bytes
(`firmware-files/wsd01/wsd01_905_stock.bin`) and the decompiled binaries.
Shared structure is described in `../wsd01_1008_stock/01-container.md`; only
differences are recorded here.

## Container header (offset 0x00, 28 bytes) — observed

```text
66 70 6b 67 04 57 53 44 00 01 89 03 00 00 00 50
4b 01 01 14 00 00 00 01 80 00 00 00 31 18 10 06
```

| Offset | Len | Bytes | Field | 905 value | 1008 value |
| --- | --- | --- | --- | --- | --- |
| 0x00 | 4 | `66 70 6b 67` | magic | `fpkg` | `fpkg` (same) |
| 0x04 | 1 | `04` | product_name_len | 4 | 4 (same) |
| 0x05 | 4 | `57 53 44 00` | product_name | `WSD\0` | same |
| 0x09 | 1 | `01` | firmware_type | 1 | 1 (same) |
| 0x0a | 4 | `89 03 00 00` | firmware_version | **`0x389` = 905** | `0x3f0` = 1008 |
| 0x0e | 4 | `00 50 4b 01` | firmware_size | `0x014B5000` = 21,712,896 | **same** |
| 0x12 | 1 | `01` | checksum_type | 1 (SHA-1) | 1 (same) |
| 0x13 | 4 | `14 00 00 00` | checksum_size | 20 | 20 (same) |
| 0x17 | 1 | `01` | signature_type | 1 (RSA) | 1 (same) |
| 0x18 | 4 | `80 00 00 00` | signature_size | 128 (RSA-1024) | 128 (same) |
| 0x1c | — | `31 18 10 06` | UBIFS superblock magic | at `0x1C` | same |

**Only the `firmware_version` field differs.** The container layout, the
payload length (`firmware_size`), the total file size (21,713,072 B), and the
148-byte trailer structure (20-byte SHA-1 + 128-byte RSA-1024 signature) are
identical to 1008. The two images differ only in payload content and version.

## Version / build / kernel delta — observed

| Fact | 905 | 1008 |
| --- | --- | --- |
| `etc/issue` version | `Withings "WSD" version 905` | `… version 1008` |
| Build stamp | `fdusanter … Thu Feb 11 10:06:28 CET 2016` | `mcassard … Tue Mar 14 17:20:28 CET 2017` |
| Build host | `fdusanter-Precision-M4600` | `mcassard-Precision-M4800` |
| Vendor build-path root | `/home/fdusanter/git_wsd_release/…` | `/home/mcassard/workspace/linux-wbp-5/…` |
| Kernel | Linux 3.14.0 | Linux 3.14.0 (same) |
| Platform | i.MX28 / ARM926EJ-S (same) | — |

The build-path root is visible in the Withings-own binaries (e.g.
`seqmand`: `/home/fdusanter/git_wsd_release/system/seqmand/sm_seq_manager.c`).

## Rootfs / inventory delta — observed

| Metric | 905 | 1008 |
| --- | --- | --- |
| UBIFS regular files | 596 | 616 |
| UBIFS symlinks | 344 | 338 |
| Total entries | 940 | 954 |
| ELFs in inventory | 228 | 225 |
| ELFs marked `own` | 113 | 110 |

## Own-binary set present / absent / renamed vs 1008 — observed

Comparison of the decompiled (own-marked) binary set, cross-checked against the
905 `extracted/ubi/` tree:

**Present in 905, absent in 1008** (all verified present in `extracted/ubi/`):

| Binary | Path in 905 | Note |
| --- | --- | --- |
| `libiapd.so` | `usr/lib/libiapd.so` | iAP support split into a library; 1008 folds this differently (no standalone `libiapd.so`). |
| `withings-bluez-agent` | `usr/bin/withings-bluez-agent` | Withings BlueZ pairing agent binary; replaced by the `bluezd` service wrapper in 1008. |
| `test_led_driver` | `usr/bin/test_led_driver` | Factory/bring-up test tool. |
| `test_rfcomm` | `usr/bin/test_rfcomm` | Factory/bring-up test tool. |
| `test_sdp` | `usr/bin/test_sdp` | Factory/bring-up test tool. |
| `test_slider` | `usr/bin/test_slider` | Factory/bring-up test tool. |

**Present in 1008, absent in 905** (verified absent from `extracted/ubi/`):

| Binary | Note |
| --- | --- |
| `bluezd` | BlueZ supervision daemon added in 1008 (905 uses `withings-bluez-agent` + the test tools directly). |
| `screend` | Slider/display daemon present in 1008's service set; not an own-marked binary in 905. |
| `libkiss_fft.so` | KISS-FFT split into its own `.so` in 1008; in 905 the FFT is statically linked into `mmid` (inferred — `mmid` imports `kiss_fft` in both). |

The drift is consistent with a ~13-month-older build where Bluetooth
bring-up/test tooling was still shipped and some daemons/libraries had not yet
been refactored out. None of these moves is security-relevant on its own; the
security deltas are in `02-security-delta.md`.
