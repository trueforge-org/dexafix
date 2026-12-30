# WSD01 905 — Withings Aura "Connected Alarm Clock" (static analysis, delta)

This write-up documents **wsd01 firmware version 905 only as a DELTA** against
the fully analysed sibling build **1008** (`../wsd01_1008_stock/`). Shared
facts (the fpkg container format, the UBIFS layout, the i.MX28/ARM926EJ-S
platform, the daemon roster, the OSS component list) are **not repeated**;
read the 1008 write-up for them. This document and its siblings record only
what differs, with the headline being: **905 is the PRE-remediation,
vulnerable Aura build** that courk.cc reverse-engineered and exploited; 1008
(2017-03-14) is the post-remediation build that removed both flaws.

## Identity (observed)

- **File:** `firmware-files/wsd01/wsd01_905_stock.bin`, **21,713,072 bytes**
  (byte-for-byte the same total size as 1008).
- **SHA-256:** `23304685fb52ba8e6507c746e25501861aac9d5bbd530c10b154c640452e79c3`.
- **Version banner** (`extracted/ubi/etc/issue`):
  `Withings "WSD" version 905`, `Compiled on fdusanter-Precision-M4600 by
  fdusanter Thu Feb 11 10:06:28 CET 2016`. The build **date (2016-02-11)** and
  the **builder/host (`fdusanter` / `fdusanter-Precision-M4600`)** both differ
  from 1008 (`mcassard` / `mcassard-Precision-M4800`, 2017-03-14) — 905 is ~13
  months older.
- **Container:** fpkg, `firmware_version` field `89 03 00 00` = `0x389` =
  **905** (header at offset `0x00`; see `01-delta.md`). Same product `WSD`,
  same `firmware_size` `0x014B5000`, same SHA-1 + RSA-1024 trailer as 1008.
- **Kernel:** **Linux 3.14.0** — same as 1008 (`uImage` name `Linux-3.14.0`;
  `lib/modules/3.14.0/`).
- **Device:** Withings Aura bedside dock / connected alarm clock, fpkg family
  `WSD`, i.MX28 (ARM926EJ-S, ARMv5TE soft-float) — unchanged from 1008.

## Summary

905 is the same Withings Aura stock firmware as 1008 — same fpkg container,
same bare-UBIFS rootfs, same Buildroot/BusyBox/runit stack, same signed-update
gate (identical `/etc/pubkey.pem`), same daemon set (`nm`, `mmid`, `seqmand`,
`iapd`/`rfcommd`, `sessiond`, `wppBridged`, `updated`). What differs is that
905 **still contains the two vulnerabilities courk.cc documented** and 1008
had fixed: (1) the Bluetooth `cmd_perso` (WPP command `0x205`) /
`wpp_unpack_perso` stack buffer overflow, and (2) the `seqmand` cleartext-HTTP
sequence manifest with an unsanitised per-entry path join. Both are confirmed
below against this image's decompiled code.

## Same as 1008 / differs from 1008 (headline)

**Same as 1008 (not re-documented here):**

- fpkg container structure: 28-byte prefix + bare UBIFS (LEB `0x1F000`) +
  148-byte trailer (20-byte SHA-1 + 128-byte RSA-1024 sig).
- On-device signed-update gate: `libfpkg.so` `fpkg_read_verify_f` does
  `RSA_verify(NID_sha1, digest, 20, sig, …)` against `/etc/pubkey.pem`.
- **Firmware-signing key is byte-identical:** `etc/pubkey.pem` SHA-256
  `b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5` and
  `etc/usb_hd_hotplug.pub.pem` SHA-256
  `c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72` — both
  match 1008 exactly. The signing posture was **not** part of the remediation.
- Kernel 3.14.0, i.MX28 platform, BusyBox/runit/Dropbear userspace, USB
  `usb_hd_hotplug` signed-script/flash/copy-logs gate, SSH gating.

**Differs from 1008 (this is a PRE-REMEDIATION build):**

1. **`cmd_perso` 0x205 / `wpp_unpack_perso` overflow is PRESENT** (removed in
   1008). `nm` handler `FUN_0003ce4c` @ **`0x3ce4c`** (exactly courk's
   `fcn.0x3ce4c`) + `libpairing.so` `wpp_unpack_perso` @ **`0x3b184`** feeding
   the unbounded field copier `FUN_00021394` @ **`0x21394`**. See
   `02-security-delta.md`.
2. **`seqmand` fetches its manifest over cleartext HTTP** (HTTPS in 1008):
   `http://static.withings.com/content/aura/sequences-v3/aura_seq_list.csv`,
   with a per-entry path join at `FUN_0000ae98` @ **`0xae98`** and no `../`
   sanitiser traced. See `02-security-delta.md`.
3. Build identity: `fdusanter` / 2016-02-11 vs `mcassard` / 2017-03-14; vendor
   build-path root `/home/fdusanter/git_wsd_release/…` vs
   `/home/mcassard/workspace/linux-wbp-5/…`.
4. Own-binary set drift (`01-delta.md`): 905 additionally ships `libiapd.so`,
   `withings-bluez-agent`, and `test_{led_driver,rfcomm,sdp,slider}`; 1008
   instead ships `bluezd`, `screend`, `libkiss_fft.so`.

## Coverage

- **Container byte-map:** header parsed (`01-delta.md`); layout identical to
  1008 (prefix + one UBIFS + SHA-1/RSA trailer). 100% at container level.
- **Filesystem:** one bare UBIFS, extracted to `extracted/ubi/` — **596
  regular files + 344 symlinks = 940 entries**.
- **ELF inventory** (`elf-evidence/elf-inventory.json`): **228 ELFs**, 113
  marked `own` (same build-path heuristic caveat as 1008). 110 own-marked
  binaries decompiled with headless Ghidra (ARMv5TE soft-float) under
  `elf-decompiled/<label>/functions/`.
- **Vulnerability reconciliation:** both courk findings traced to concrete
  decompiled functions with addresses (`02-security-delta.md`).

## Open questions (unknown)

1. The runtime WPP command id `0x205` → `FUN_0003ce4c` binding is not a literal
   in the stripped `nm` (dispatch is a computed/table jump); the function
   identity rests on the address matching courk's `fcn.0x3ce4c` and on its
   `perso` call graph, not on a recovered `case 0x205`.
2. Whether any caller bounds the `seqmand` per-entry manifest name before the
   `%s/%s` join — no sanitiser was found, but absence of evidence in stripped
   code is not proof; the cleartext-HTTP delivery is the unambiguous change.
3. Exact RFCOMM channel for the "Wireless iAP" service at runtime (same
   `0x%02x` runtime field as 1008).

## How to reproduce

- SHA-256: `sha256sum firmware-files/wsd01/wsd01_905_stock.bin`.
- fpkg header: `od -A d -t x1 -N 32 firmware-files/wsd01/wsd01_905_stock.bin`
  (magic `fpkg`; version bytes `89 03 00 00` = 905; UBIFS magic `31 18 10 06`
  at `0x1C`).
- Rootfs already extracted to `extracted/ubi/`; ELF pseudocode already produced
  under `elf-decompiled/<label>/functions/` (same toolchain as 1008's README).
- Vulnerable functions: `elf-decompiled/nm/functions/FUN_0003ce4c@0003ce4c.c`,
  `elf-decompiled/libpairing.so/functions/FUN_00021394@00021394.c`,
  `elf-decompiled/seqmand/functions/FUN_0000ae98@0000ae98.c`.

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- server certificates (not kept)
- public CAs (not kept)
- [signing keys](../../../../../certificates/signing-keys/README.md)
