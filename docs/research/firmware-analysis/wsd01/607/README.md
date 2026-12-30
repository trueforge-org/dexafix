# WSD01 607 — Withings Aura (static analysis, DELTA vs 1008)

This is a **delta write-up**. It records only what differs from the full
`wsd01_1008_stock` analysis; every shared fact (fpkg container shape, UBIFS,
the i.MX28 / ARM926EJ-S platform, the Withings daemon roster, the OSS stack,
the D-Bus/runit boot model) is stated once in the 1008 docs and referenced
here, not repeated. Read the 1008 `README.md` first.

Static analysis only; nothing from the image was executed.

## Identity (observed)

- **File.** `firmware-files/wsd01/wsd01_607_stock.bin`, **34,283,696 bytes**,
  SHA-256 `1379cfdb4317ae0f4c691df877124581d26bba936c6c117190cfe89964e6c245`.
- **Version banner** (`extracted/ubi/etc/issue`):
  `Withings "WSD" version 607`, and
  `Compiled on  dell-mcassard  by mcassard  Fri Jun 26 16:17:55 CEST 2015`.
  **Build date 2015-06-26** — the earliest of the four Aura revisions, ~21
  months before the 1008 build (2017-03-14).
- **BusyBox banner** (`bin/busybox`): `BusyBox v1.22.1 (2015-06-26 15:58:27
  CEST)` — corroborates the build date.
- **Build tree** baked into the binaries is `linux-release-2`
  (`/home/mcassard/workspace/linux-release-2/...`), **not** 1008's
  `linux-wbp-5` — a distinct internal branch, built on host `dell-mcassard`
  (1008: `mcassard-Precision-M4800`).
- Same device: FCC `XNAWSD01`, fpkg family `WSD`, `model = "Withings Smart
  Dock"`, `compatible = "withings,wsd01","fsl,imx28"`, ARM926EJ-S. The two
  device trees (`withings-wsd01a.dtb`, `withings-wsd01b.dtb`) are
  **byte-identical** to 1008 (same SHA-256), so the hardware description never
  changed between 607 and 1008.

## One-paragraph summary

607 is the **pre-remediation** Aura firmware. It is the same fpkg → bare-UBIFS
→ SHA-1+RSA-trailer container as 1008 (`01-delta.md`), on the same Linux
3.14.0 / i.MX28 platform, with the same signed-firmware chain and the same
1024-bit signing key. What differs is almost entirely **security posture and
component age**: both vulnerabilities courk.cc reported are present here — the
Bluetooth `cmd_perso` / `wpp_unpack_perso` handler (with an `exec_pipe`
fork/exec surface) lives in `nm`, and `seqmand` fetches its sequence manifest
over **cleartext HTTP** (`sequences-v2`). On top of that, 607 ships an
**unconditional** Dropbear 0.52 SSH service, has **no** signed-script / log-
encryption USB subsystem (the 4096-bit `usb_hd_hotplug.pub.pem` key is absent),
and carries markedly older OSS (curl 7.20.0, SQLite 3.7.5, Avahi 0.6.30,
OpenSSL SONAME .32, FFmpeg/libav .55/.53). Spotify, XMPP and the `integrity_check`
tool do not exist yet. See `02-security-delta.md`.

## Same as 1008 / differs from 1008 (headline)

**Same as 1008 (by reference, not re-derived):**

- Container: 28-byte fpkg prefix → bare UBIFS at `0x1C` (LEB `0x1F000`, magic
  recurs k=0..3) → 148-byte trailer (20-byte SHA-1 + 128-byte RSA-1024).
- Signed-firmware chain: `libfpkg.so` `fpkg_read_verify_f` →
  `PEM_read_RSA_PUBKEY` + `RSA_verify` against `etc/pubkey.pem`
  (**identical** 1024-bit key, SHA-256 `b569751d…b90d5`). OTA/USB flashing both
  funnel through it.
- Platform: Linux **3.14.0**, i.MX28 ARM926EJ-S (ARMv5TE soft-float); both
  DTBs byte-identical to 1008.
- Daemon roster and roles: `nm`, `mmid`, `seqmand`, `iapd`/`rfcommd`/
  `libpairing.so`, `sessiond`, `wppBridged`, `updated`/`updatefw`/`libufw.so`.
  runit under `/var/service`, D-Bus system bus, Broadcom Wi-Fi/BT.

**Differs from 1008:**

1. **courk `cmd_perso` 0x205 handler: PRESENT** in `nm` (gone in 1008).
2. **`seqmand` manifest over cleartext HTTP** (`sequences-v2`); 1008 uses HTTPS
   `sequences-v3`.
3. **SSH runs unconditionally** — `exec dropbear -F`, Dropbear **0.52**, enabled
   in `runlevels.conf`; no `static/settings/ssh` gate, no `set_ssh_enable`.
4. **No signed-script / encrypted-log USB subsystem** — `usb_hd_hotplug.pub.pem`
   (4096-bit key) absent; `usb_hd_hotplug` has no `check_signed_script`, copies
   logs in cleartext.
5. **Older OSS**: curl 7.20.0, Dropbear 0.52, SQLite 3.7.5, Avahi 0.6.30,
   OpenSSL SONAME .32, FFmpeg/libav .55/.53 (1008: 7.42.1 / 2015.68 / 3.8.11.1
   / 0.6.31 / .35 / .56/.54).
6. **Feature set smaller**: no Spotify SDK, no `xmppd`, no `screend`, no
   `bluezd`, no `integrity_check`, no `wlogin`, no `runsv_exec_ratelimited`.
   New in 607: `withings-bluez-agent`, `iphone_usb_detect`,
   `wsm_add`/`wsm_detect`/`wsm_rm`, and `test_*` bring-up tools.
7. Larger image (34.3 MB vs 21.7 MB) and different build tree
   (`linux-release-2`).

## Coverage

- **Container byte-map**: 100% (prefix + UBIFS span + 148-byte trailer),
  `01-delta.md`.
- **Filesystem**: one bare UBIFS, extracted to `extracted/ubi/` —
  **618 files + 338 symlinks = 956 entries**.
- **ELF inventory** (`elf-evidence/elf-inventory.json`): **220 ELFs**, 105
  marked `own` (the "withings-marker" over-count caveat from 1008 applies).
  All `own` binaries decompiled to `elf-decompiled/<label>/functions/*.c`.
- **Own-binary documentation**: the security-relevant set (`nm`, `seqmand`,
  `libfpkg.so`, `usb_hd_hotplug`, the SSH/service scripts) is covered against
  evidence; the remaining daemons are documented by delta only where they
  differ from 1008 (`functions.md`).

## Open questions (unknown)

1. The literal WPP command id `0x205` (courk's number for `cmd_perso`) was not
   located as an immediate in the decompile: the real `wpp_unpack_perso` body
   lives in a code region Ghidra truncated ("bad instruction data"). The
   handler's **presence** is certain from the `pairing_cmd_perso` string family
   and `FUN_0003badc` (below); the exact command number is taken from courk and
   marked inferred.
2. Whether `seqmand`'s per-entry `%s/%s` path join sanitizes traversal — as in
   1008, no sanitizer was traced; but here the cleartext-HTTP delivery makes the
   full courk MITM path reachable regardless.

## How to reproduce

- `sha256sum firmware-files/wsd01/wsd01_607_stock.bin`.
- fpkg header: `od -A d -t x1 -N 32 <bin>` — version word `5f 02 00 00` =
  `0x25f` = 607 at `0x0a`; UBIFS magic `31 18 10 06` at `0x1C`.
- Trailer: last 148 bytes = 20-byte SHA-1 + 128-byte RSA (`od -A d -t x1 -j
  $((size-148)) <bin>`).
- Extraction (already run) produced `extracted/ubi/` (bare UBIFS), same recipe
  as 1008 `02-filesystems.md`.
- Decompile (already run): headless Ghidra, ARMv5TE soft-float; output under
  `elf-decompiled/<label>/functions/`, inventory in `elf-evidence/`.

## Extracted certificates

What was recovered from this image is in the repository's
[`certificates/`](../../../../../certificates/README.md) folder:

- [signing keys](../../../../../certificates/signing-keys/README.md)
