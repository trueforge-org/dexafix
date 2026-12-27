# 02 — Filesystems

## Root filesystem: UBIFS (not JFFS2/SquashFS)

The rootfs is a **bare UBIFS** image (no UBI device layer) placed directly after the
30-byte `fpkg` prefix.

| UBIFS parameter | Value | Source |
| --- | --- | --- |
| Start offset | 0x1E (30) | `fpkg` firmware offset; SB magic `31 18 10 06` at 0x1E (observed) |
| Node magic | 0x06101831 | superblock common header, node_type = 6 (SB) (observed) |
| LEB / erase-block size | 0x1F000 (126,976) | SB `leb_size` at 0x3D (observed) |
| Min-I/O size | 0x800 (2,048) | per the batch brief; consistent with the SB |
| Compression | LZO | per the batch brief |
| Format version | 4 | per the batch brief |

Byte 62+ of the file (`00 08 00 00 / 00 f0 01 00 / fd 00 00 00 / e8 03 00 00`)
decodes as min_io/leb_size(0x1F000)/leb_cnt(253)/max_leb_cnt(1000) (observed).

### Extraction (already performed)

```sh
dd if=wbp02_168_stock.bin bs=1 skip=30 of=rootfs.ubifs     # strip the 0x1E prefix
ubireader_extract_files -k -o out rootfs.ubifs             # ubi_reader (unblob venv)
```

The result is on disk at **`extracted/ubi/`**. The "Operation not permitted" DEV-node
warnings during extraction are harmless. No JFFS2 reader was needed — the signature
map's `jffs2_node` (0x1985) hits inside the image are coincidental matches in
compressed/binary data, not a JFFS2 layer.

### File inventory (summary)

- **671 regular files, 338 symlinks, ~59 MB** uncompressed. Datestamp `Jul 1 2015`
  throughout, matching the `/etc/issue` build stamp.

| Area | Files | Links | Contents |
| --- | --- | --- | --- |
| `/bin` | 8 | 83 | BusyBox + applet symlinks |
| `/sbin` | 2 | 65 | BusyBox applet symlinks + `updatefw`, `syslogd_withings` |
| `/usr/bin` | 96 | 148 | Withings daemons/CLIs + stock tools + firmware blobs |
| `/usr/sbin` | 79 | 37 | `netlink` (`nl-*`) tools, `recv_image`/`serve_image`, `bin2nand`, `pddcustomize` |
| `/usr/lib` | 86 | 0 | shared libraries (own + stock OSS + OpenCV + libav) |
| `/lib` | 117 | 2 | C runtime, `libstdc++`, firmware/power libs |
| `/lib/modules/3.14.0` | 102 | 2 | kernel modules (Wi-Fi, camera, audio, crypto, w1, xfrm) |
| `/etc` | 82 | 2 | init scripts, service config, certs, keys |

A full per-file list with sizes/SHA-256 is best produced on demand
(`find extracted/ubi -type f -exec sha256sum {} +`); it is not reproduced here to
keep the document readable. The ELF subset (344 files) is already hashed in
`elf-evidence/elf-inventory.json`.

### Config partitions (runtime, not in the image)

`/etc/config/{board,runtime,user}` are **empty mount points**; `rcS` mounts tmpfs
over `board` and `runtime`, and `userfs` mounts `user`. Persistent device config
(MAC, firmware version, Wi-Fi slots, VOC calibration) lives in a separate NAND
area read through `libconf.so`/`confutil` (e.g. `confutil -g board/mac_addr`,
`board/firmware_version`), not in this rootfs image. (observed)

## Embedded images carried in the rootfs

Stored as ordinary files for the self-update path (see [`06-update.md`](06-update.md)):

- `./uImage` (3,364,701 B) — the running Linux kernel.
- `usr/share/u-boot_wbp02-17.img` (343,532 B) — U-Boot image; `usr/share/u-boot.issue`
  names it.
- `usr/bin/gc6500-fw.img` (3,814,384 B) — GEO Semiconductor GC6500 camera-SoC firmware.
- `usr/bin/STM32_fw.bin` (10,004 B) — STM32 MCU firmware.

These four are opaque blobs (not Linux ELFs) and were not decompiled.
