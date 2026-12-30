# WSD01 1206 — Withings Aura "Connected Alarm Clock" (static analysis, delta)

This write-up describes **only what differs from the 1008 image**. The full
device description (fpkg container, UBIFS, boot chain, daemons, courk.cc
reconciliation) lives in `../wsd01_1008_stock/` and is referenced, not repeated.

**Identity (observed).** `firmware-files/wsd01/wsd01_1206_stock.bin`,
22,220,976 bytes, SHA-256
`77f7c3f45d7a86c6cfcf4125edcadc2d284f7b52e3a61c7730dd486e65bd7462`.
On-device version banner (`etc/issue`):

```text
Withings "WSD" version 1206
Compiled on  BN6RYY1  by mcassard  Thu Nov 30 14:09:23 CET 2017
```

Build date **2017-11-30** (the 1008 image was 2017-03-14); builder host string
changed from `mcassard-Precision-M4800` to `BN6RYY1`. Same device as 1008:
`model = "Withings Smart Dock"`, `compatible = "withings,wsd01", "fsl,imx28"`,
`cpu = arm,arm926ej-s` (ARMv5TE soft-float, NXP/Freescale i.MX28). This is the
**latest** of the four Aura revisions (607, 905, 1008, 1206).

**Exact kernel version (observed): Linux 3.14.36** — up from 3.14.0 on 1008.
Confirmed in two places in the bytes: the `uImage` name field reads
`Linux-3.14.36`, and the module tree is `lib/modules/3.14.36/`.

## Summary

Same container shape as 1008 (28-byte fpkg prefix → bare UBIFS at `0x1C`,
LEB `0x1F000` → 148-byte SHA-1 + RSA-1024 trailer; see `01-delta.md`) and the
same signed-update gate (`libfpkg.so` `RSA_verify` against the byte-identical
`etc/pubkey.pem`). The differences are a **newer kernel**, a **re-platformed
TLS/crypto and Wi-Fi stack**, a reshaped Withings daemon set, and visible
**network-service hardening**. The two courk.cc vulnerabilities fixed in 1008
remain fixed here.

## Same as 1008 / differs from 1008 (headline)

Same as 1008:

- fpkg container format and field layout; UBIFS LEB `0x1F000`; 148-byte
  SHA-1 + RSA-1024 signed trailer (`01-delta.md`).
- Firmware-signing key `etc/pubkey.pem` and USB key
  `etc/usb_hd_hotplug.pub.pem` — **byte-identical** (same SHA-256).
- `libfpkg.so` on-device `RSA_verify(NID_sha1, …)` integrity gate.
- `usb_hd_hotplug` signed-script / `flash_from_usb` / `copy_logs` /
  `set_ssh_enable` flow; SSH gated by `static/settings/ssh`.
- Core Withings daemons `nm`, `mmid`, `seqmand`, `sessiond`, `wppBridged`,
  `iapd`, `rfcommd`, `updated`, `timed`, `xmppd`.
- Dropbear 768-bit RSA host-key *fallback* still present (not fixed).
- `seqmand` sequence CDN over **HTTPS**; **no `*perso*`** code in `nm`.

Differs from 1008:

- **Kernel 3.14.0 → 3.14.36** (`lib/modules/3.14.36/`, `uImage` `Linux-3.14.36`).
- **Crypto stack re-platformed: OpenSSL 1.0.x → LibreSSL 2.5.5**
  (`libcrypto.so.35`/`libssl.so.35` → `libcrypto.so.41`/`libssl.so.43` +
  new `libtls.so.15`, `ocspcheck`).
- **Wi-Fi re-architected: proprietary Broadcom DHD (`dhd.ko`, `wl`) →
  mainline `brcmfmac`/`cfg80211` + `wpa_supplicant` 2.6 + `libnl` + `iw`**.
- **Network-service hardening:** `telnet`/`telnetd` removed; `ftpd`, `tftp`,
  `tftpd`, `udhcpd`, `dhcprelay`, `tcpdump` removed; account applets
  (`passwd`, `adduser`, …) removed; SSH root `authorized_keys`/`board/test_key`
  injection removed from the `sshd` service; `flash_otp_lock/write` added.
- **Daemon reshaping:** `connection_manager` (USB-HID WPP bridge) removed; new
  `wppd` + `wpproute_cli` + `libwpproute.so`; `wsmd` now shipped as a binary.
- Stock-OSS bumps: BusyBox 1.22.1 → 1.25.1, curl 7.42.1 → 7.56.0, Dropbear
  2015.68 → 2017.75, BlueZ 5.27 → 5.43, Avahi 0.6.31 → 0.7, sqlite 3.8.11.1
  → 3.20.1, libevent `.so.5` → `.so.6`.

See `01-delta.md` (container/version/binary set), `02-security-delta.md`
(courk reconciliation + hardening), `functions.md` (own-binary diffs),
`strings.md` (changed strings).

## Coverage

- **Container byte-map:** 100% (prefix + UBIFS span + trailer), parsed in
  `01-delta.md` and reconciled with the 1008 parser.
- **Filesystem:** one bare UBIFS, extracted to `extracted/ubi/` (same layout as
  1008; the directory is `ubi/` here rather than `rootfs/`).
- **ELF inventory:** 265 ELFs (`elf-evidence/elf-inventory.json`), 146 marked
  `own`, 119 `stock`. Headless-Ghidra pseudocode for 146 labels under
  `elf-decompiled/<label>/functions/` — **35,647** decompiled functions.
- **Device trees:** `withings-wsd01a.dtb`/`...b.dtb` present as before (board
  revisions; not re-diffed here — unchanged role).

## How to reproduce

- SHA-256: `sha256sum firmware-files/wsd01/wsd01_1206_stock.bin`.
- fpkg header: first 28 bytes; UBIFS begins at `0x1C` (superblock magic
  `31 18 10 06`): `od -A d -t x1 -N 32 <bin>`.
- Version/kernel: `cat extracted/ubi/etc/issue`;
  `dd if=extracted/ubi/uImage bs=1 skip=32 count=32 | tr -d '\0'`;
  `ls extracted/ubi/lib/modules/`.
- Binary-set diff vs 1008: `find … | LC_ALL=C sort` over `bin sbin usr/bin
  usr/sbin usr/lib lib` in each tree, then `comm`.

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- public CAs (not kept)
- [signing keys](../../../../../certificates/signing-keys/README.md)
