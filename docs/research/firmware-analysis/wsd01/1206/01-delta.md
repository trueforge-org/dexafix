# 01 — Container, version and binary-set delta vs 1008

All offsets/values **observed** from `wsd01_1206_stock.bin` (22,220,976 bytes)
and compared against `../wsd01_1008_stock/01-container.md`. The container format
is **unchanged**; only the version word and the payload size differ.

## fpkg header (offset 0x00, 28 bytes) — observed

Observed prefix bytes:
`66706b67 04 57534400 01 b6040000 00001053 01 14000000 01 80000000`

| Offset | Len | Bytes | Field | Value | vs 1008 |
| --- | --- | --- | --- | --- | --- |
| 0x00 | 4 | `66 70 6b 67` | magic | `"fpkg"` | same |
| 0x04 | 1 | `04` | product_name_len | 4 | same |
| 0x05 | 4 | `57 53 44 00` | product_name | `"WSD\0"` | same |
| 0x09 | 1 | `01` | firmware_type | 1 | same |
| 0x0a | 4 | `b6 04 00 00` | firmware_version | `0x4b6` = **1206** | 1008 → 1206 |
| 0x0e | 4 | `00 10 53 01` | firmware_size | `0x01531000` = **22,220,800** | +507,904 B |
| 0x12 | 1 | `01` | checksum_type | 1 (SHA-1) | same |
| 0x13 | 4 | `14 00 00 00` | checksum_size | 20 | same |
| 0x17 | 1 | `01` | signature_type | 1 (RSA) | same |
| 0x18 | 4 | `80 00 00 00` | signature_size | 128 (RSA-1024) | same |
| 0x1c | — | `31 18 10 06` | UBIFS superblock magic | payload begins | same |

`firmware_size` (22,220,800) + 28-byte prefix + 148-byte trailer = 22,220,976 =
file size (checks out, as in 1008).

## UBIFS payload — observed, unchanged layout

Bare UBIFS, no UBI volume layer; LEB/erase-block `0x1F000` = 126,976. The
superblock magic `31 18 10 06` recurs at `0x1C + k*0x1F000` (verified k = 0..3:
offsets 28, 127004, 253980, 380956). Extracted to `extracted/ubi/` (same tree
shape as 1008's `extracted/rootfs/`; directory renamed only).

## Signature / checksum trailer (last 148 bytes) — observed

20-byte SHA-1 digest followed by a 128-byte RSA-1024 signature, preceded by
`0xFF` UBIFS padding — identical structure to 1008. Hashes of the trailer bytes
(never the values):

| Item | Length | SHA-256 of the bytes |
| --- | --- | --- |
| SHA-1 digest | 20 | `60054b9af071d348f7708d0accf3fff2aa99f4e6ccea6083d8d90649722d3d54` |
| RSA signature | 128 | `143721263915862edc43c4a70acd16bdd3a415553b8a79e04cfd136580298e04` |

(1008's trailer hashes differ, as expected — different payload, same scheme.)
The verify path (`libfpkg.so` `fpkg_read_verify_f` → `RSA_verify(NID_sha1, …)`
against `etc/pubkey.pem`) is unchanged; see `02-security-delta.md`.

## Version / build / kernel deltas — observed

| Item | 1008 | 1206 |
| --- | --- | --- |
| `etc/issue` version | `version 1008` | `version 1206` |
| Build date | `Tue Mar 14 17:20:28 CET 2017` | `Thu Nov 30 14:09:23 CET 2017` |
| Builder host | `mcassard-Precision-M4800` | `BN6RYY1` |
| Internal build tree | `linux-wbp-5` | `linux-release` (build-path strings) |
| Kernel (`uImage` name) | `Linux-3.14.0` | `Linux-3.14.36` |
| Module tree | `lib/modules/3.14.0/` | `lib/modules/3.14.36/` |
| BusyBox | 1.22.1 (2017-03-14) | 1.25.1 (2017-11-30) |

The internal build-path prefix baked into every binary changed from
`/home/mcassard/workspace/linux-wbp-5/` to
`/home/mcassard/workspace/linux-release/` (observed in `nm`, `libssl.so.43`,
etc.) — a build-tree rename, **inferred** to be a release-branch split.

## Own-binary / component set vs 1008 (observed)

File-set diff over `bin sbin usr/bin usr/sbin usr/lib lib` (names only;
`LC_ALL=C sort` + `comm`). Kernel-module and `libnl/cli/*` plugin noise elided.

### Removed in 1206

- **Wi-Fi (proprietary):** `lib/modules/3.14.0/misc/dhd.ko`, `usr/bin/wl`
  (Broadcom DHD driver + `wl` tool).
- **Daemon:** `usr/bin/connection_manager` (USB-HID WPP bridge; no `libusb`
  consumer remains in the image).
- **Network services/tools:** `usr/sbin/telnetd`, `usr/bin/telnet`,
  `usr/sbin/ftpd`, `usr/bin/tftp`, `usr/sbin/tftpd`, `usr/sbin/udhcpd`,
  `usr/bin/dumpleases`, `usr/sbin/dhcprelay`, `usr/sbin/tcpdump`.
- **Account management:** `usr/bin/passwd`, `usr/bin/mkpasswd`,
  `usr/sbin/chpasswd`, `usr/sbin/adduser`, `usr/sbin/addgroup`,
  `usr/sbin/deluser`, `usr/sbin/delgroup`.
- **Flash/NAND (legacy UBI/PFI):** `usr/sbin/ubigen`, `usr/sbin/unubi`,
  `usr/sbin/ubimirror`, `usr/sbin/ubicrc32.pl`, `usr/sbin/mkpfi`,
  `usr/sbin/pfi2bin`, `usr/sbin/pfiflash`, `usr/sbin/nand2bin`,
  `usr/sbin/bin2nand`, `usr/sbin/pddcustomize`, `usr/sbin/flash_info`,
  `usr/sbin/mkbootenv`.
- **Other:** `usr/bin/wlogin`, `usr/bin/mcaptest`, `sbin/bootchartd`,
  `usr/sbin/fbset`, `sbin/fsck.minix`, `sbin/mkfs.*`/`mke2fs`/`mkdosfs`.
- **Libraries (superseded, see below):** `libcrypto.so.35`, `libssl.so.35`,
  `libcurl.so.5`, `libevent-2.1.so.5` (+ `_openssl`/`_pthreads`),
  `libpcap.so.1`.

### Added in 1206

- **Wi-Fi (mainline stack):** `lib/modules/3.14.36/misc/brcmfmac.ko`,
  `brcmutil.ko`, `cfg80211.ko`, `compat.ko`;
  `lib/firmware/brcm/brcmfmac4330-sdio.bin` + `.txt`; loaded via `etc/modules`
  (line `brcmfmac`). `usr/sbin/wpa_supplicant` (v2.6), `usr/sbin/wpa_cli`,
  `usr/sbin/wpa_passphrase`, `usr/lib/libwpa_client.so`. `usr/sbin/iw`,
  `usr/sbin/genl-ctrl-list`, `usr/bin/nmcli`, and the `libnl-3` family
  (`libnl-3/route/genl/nf/idiag/cli-3.so.200` + `nl-*` traffic-control tools).
- **Daemons / Withings:** `usr/bin/wppd`, `usr/bin/wpproute_cli`,
  `usr/lib/libwpproute.so` (new WPP routing layer); `usr/bin/wsmd` (binary;
  1008 shipped the `wsmd` service dir + `usr/share/wsmd` assets but no
  `usr/bin/wsmd`); `usr/bin/logconf`, `usr/bin/mkconf`; `usr/lib/libsv.so`
  (runit `sv` helper), `usr/lib/libenvuboot.so`.
- **Crypto (LibreSSL):** `usr/lib/libcrypto.so.41`, `usr/lib/libssl.so.43`,
  `usr/lib/libtls.so.15`, `usr/bin/ocspcheck`.
- **Flash/OTP:** `usr/sbin/flash_otp_lock`, `usr/sbin/flash_otp_write`,
  `usr/sbin/ubiblock`, `usr/sbin/mtdpart`, `usr/sbin/jffs2reader`,
  `sbin/uevent`.
- **Bumped libs:** `libcurl.so.4` (curl 7.56.0), `libevent-2.1.so.6`
  (+ `_openssl`/`_pthreads`).
- **Misc:** `usr/bin/alsabat`, `usr/bin/alsatplg`, `usr/bin/hex2hcd`,
  `usr/bin/gio`, `usr/bin/blkdiscard`, `usr/bin/truncate`, `usr/bin/unlink`,
  `usr/bin/shuf`, `bin/fatattr`, `usr/sbin/avahi-autoipd`,
  `usr/sbin/alsa-info.sh`.

### runit service set (`etc/init.d/services/`, observed)

Added service dirs: `wpa_supplicant`, `wppd`. Removed: `telnetd` (gone; also
commented out in `etc/runlevels.conf`: `#telnetd`). Retained: `avahi-daemon`,
`bluezd`, `iapd`, `logevent`, `mmid`, `msensor`, `nm`, `rfcommd`, `screend`,
`seqmand`, `sessiond`, `sonometer`, `spotify`, `sshd`, `timed`, `updated`,
`wppBridged`, `wsmd`, `xmppd`.
