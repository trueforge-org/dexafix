# WSD01 1008 — Withings Aura "Connected Alarm Clock" (static analysis)

**Identity (observed).** `firmware-files/wsd01_1008_stock.bin`, 21,713,072 bytes,
SHA-256 `dc87331354d10246f2731a6f8422dc764501bc2233e444af1f72c9a153bcfdbb`.
The on-device version banner (`etc/issue`) reads
`Withings "WSD" version 1008`, `Compiled on mcassard-Precision-M4800 by
mcassard Tue Mar 14 17:20:28 CET 2017`. The device trees
(`extracted/withings-wsd01a.dts`/`...b.dts`) declare
`model = "Withings Smart Dock"`, `compatible = "withings,wsd01", "fsl,imx28"`,
`cpu.compatible = "arm,arm926ej-s"`. This is the **Withings Aura** bedside
sleep dock / connected alarm clock (FCC ID `XNAWSD01`, fpkg family tag `WSD`),
an **ARM embedded-Linux appliance — not a scale**. The Bluetooth init script
sets the adapter name to `"Withings Aura <last-6-hex>"`, confirming the retail
product name directly.

This is the **primary** Aura write-up; the other `wsd01` firmware revisions
(607, 905, 1206) of the same device reference it.

## Summary

The whole file is a Withings **fpkg** container: a **28-byte header prefix**
(magic `fpkg`, parsed in `01-container.md`) followed by a **bare UBIFS**
filesystem starting at offset `0x1C`, and closed by a **148-byte trailer** (a
20-byte SHA-1 digest + a 128-byte RSA signature). There is no UBI layer, no
separate kernel/device-tree partition, and no JFFS2: the Linux kernel
(`uImage`, `Linux-3.14.0`) and both device trees are stored as ordinary files
*inside* the UBIFS rootfs (`extracted/rootfs/uImage`,
`withings-wsd01a.dtb`, `withings-wsd01b.dtb`). The rootfs is a Buildroot-style
embedded stack for a NXP/Freescale **i.MX28** (ARM926EJ-S) SoC — BusyBox
1.22.1, uClibc, OpenSSL, D-Bus, libevent, Avahi 0.6.31, BlueZ 5.27, Dropbear
2015.68 — supervised by **runit** (`runsvdir /var/service`), plus Withings'
own daemons: the network/Bluetooth/Wi-Fi/WPP hub (`nm`), the media/lamp/alarm
daemon (`mmid`), the audio-sequence downloader (`seqmand`), the iAP accessory
daemon (`iapd`) with the RFCOMM daemon (`rfcommd`) and pairing library
(`libpairing.so`), the cloud-session daemon (`sessiond`), the WPP network
bridge (`wppBridged`), and the firmware-update chain
(`updated`/`updatefw` + `libufw.so` + `libfpkg.so`).

## Headline findings (observed unless marked inferred)

- **Container is solved and fully parsed.** 28-byte fpkg prefix → UBIFS
  (LEB/erase-block `0x1F000` = 126976; the superblock magic `31 18 10 06`
  recurs at `0x1C + k*0x1F000`, verified for k=0..3) → 20-byte SHA-1 + 128-byte
  RSA signature trailer. Header fields: product `WSD`, firmware_type `1`,
  firmware_version `1008`, firmware_size `21712896`, checksum_size `20`
  (SHA-1), signature_size `128`. See `01-container.md`.
- **Firmware is signed and verified on-device.** `libfpkg.so`'s
  `fpkg_read_verify_f` (addr `0x11dd4`) reads `/etc/pubkey.pem` (1024-bit RSA)
  and calls `RSA_verify(NID_sha1, digest, 20, signature, sig_len, rsa)` — so
  the device genuinely checks the RSA signature over the SHA-1 digest, not just
  the digest. (The old "RSA_sign — dead code?" open question is resolved: the
  on-device path is `RSA_verify`; `fpkg_create`/`RSA_sign` are the
  server/build-side packing path, present but not on the flash path.)
- **Decompilation succeeded** (correcting the earlier "blocked" claim). The
  images are **ARMv5TE soft-float**; the central driver decompiled 110 ELFs
  (Withings-own + unidentified) with headless Ghidra into
  `elf-decompiled/<label>/functions/*.c`. The container, the fpkg verify path,
  the update flow and the vulnerability-reconciliation findings below are
  grounded in that decompiled C and in the on-disk scripts.
- **This 1008 image is a post-remediation (March 2017) build.** courk.cc
  reported two vulnerabilities in an earlier (905) image; both line up with
  "fixed by Withings ~March 2017", and the build date here is **2017-03-14**.
  Two concrete corroborations in the bytes: (1) the `cmd_perso` / `wpp_*perso*`
  handlers courk exploited over Bluetooth are **absent** from every binary in
  this image; (2) `seqmand` now fetches its sequence list over **HTTPS**
  (`https://static.withings.com/content/aura/sequences-v3/aura_seq_list.csv`),
  where courk observed cleartext HTTP in 905. See `05-networking.md` /
  `06-update.md`.
- **Keys/certs (kind + path + SHA-256 only, never the value).**
  `etc/pubkey.pem` — 1024-bit RSA public key, the fpkg firmware-signing key,
  SHA-256 `b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5`.
  `etc/usb_hd_hotplug.pub.pem` — 4096-bit RSA public key used to verify a
  signed USB script and to RSA-wrap exported log encryption keys, SHA-256
  `c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72`. The
  embedded fpkg trailer bytes: SHA-1 digest (20 B) SHA-256
  `4be96e9b9433903fd8ad43278c26a630ff18ef4e32d46b56041991c0644775d2`; RSA
  signature (128 B) SHA-256
  `784cd078e09cccdd93f0dd688b7e8d91b8b27f83d3b19f4a3720b2786317892f`.

## Coverage

- **Container byte-map**: 100% at the container level (prefix + UBIFS span +
  trailer), parsed in `01-container.md`. The old "unknown extra
  fpkg/ubi/squashfs signature hits" are resolved: they were pattern-scan false
  positives inside the UBIFS payload — the image is 28-byte prefix + one UBIFS,
  nothing nested.
- **Filesystem**: one UBIFS, extracted to `extracted/rootfs/` — 616 files +
  338 symlinks = 954 entries (matches `evidence/inventory.json`). See
  `02-filesystems.md`.
- **ELF inventory**: 225 ELFs. The inventory labels 110 as `own` only because
  the Withings build path is baked into every binary; `04-userspace.md`
  re-sorts these into genuine **stock OSS** (identified by name+version, not
  deep-analyzed) and genuine **Withings-own** (deep-analyzed from the
  decompiled C). Ghidra pseudocode for the decompiled set is under
  `elf-decompiled/<label>/functions/`.
- **Device trees**: both `wsd01a`/`wsd01b` decompiled with `dtc`; they are
  board-revision variants (pin-mux/pull-up + phandle differences only), not an
  A/B failover scheme. See `03-kernel.md`.

## Open questions (unknown)

1. The exact meaning of the three single `01` tag bytes in the fpkg header
   (at `0x09`, `0x12`, `0x17`) — read here as firmware_type / checksum_type /
   signature_type enum selectors (value 1 = SHA-1 / RSA), consistent with the
   parser in `fpkg_read`, but the enum tables themselves are not named in the
   stripped binary.
2. Whether `seqmand`'s per-entry download path still allows the directory
   traversal courk reported for 905 — the CSV is now fetched over HTTPS from
   the Withings CDN (removing the trivial MITM delivery), and no local
   sanitization was traced in full; see `05-networking.md`.
3. The precise RFCOMM channel numbers used at runtime — the SDP record
   advertises a "Wireless iAP" service with the channel as a runtime `0x%02x`
   field; courk reports channels 3 and 9 for the Android app.

## How to reproduce

- SHA-256 of the image: `sha256sum firmware-files/wsd01_1008_stock.bin`.
- fpkg header: first 28 bytes are the prefix; UBIFS begins at `0x1C`
  (`od -A d -t x1 -N 32 <bin>`; superblock magic `31 18 10 06`).
- Extraction (already run): `dd if=<bin> bs=1 skip=28 iflag=skip_bytes
  of=rootfs.ubifs` then `ubireader_extract_files -k -o extracted/rootfs
  rootfs.ubifs` (ubi_reader from `/config/tools/unblob-venv/bin`). The
  DEV-node "Operation not permitted" warnings are harmless.
- Device trees: `dtc -I dtb -O dts extracted/rootfs/withings-wsd01a.dtb`.
- ELF decompile (already run by the central driver): headless Ghidra
  (`analyzeHeadless` + `GhidraDecompileDump.java`), ARMv5TE soft-float;
  output in `elf-decompiled/<label>/functions/*.c`, inventory in
  `elf-evidence/elf-inventory.json`.

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- public CAs (not kept)
- [signing keys](../../../../../certificates/signing-keys/README.md)
