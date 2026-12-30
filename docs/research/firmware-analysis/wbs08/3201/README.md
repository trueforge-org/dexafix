# WBS08 3201 — Body Scan

The WBS08 is a Withings smart scale (Body Scan): a weighing scale with a
bioimpedance and
electrocardiogram front end. This entry describes the stock 3201 image; it is
not a hardware test
or a DexaFix support profile. DexaFix does not support the WBS08 wire protocol
([more-devices plan](../../../../developer/21-more-withings-devices-plan.md));
this is static
research only, and nothing from the image was executed.

- File: `wbs08_3201_stock.bin`
- Image size: 1,325,892 bytes
- SHA-256: `35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784`
- Format: a Withings TLV container with a 44-byte outer preamble and a
  whole-file trailer CRC
  around a WBS13-style four-record header; application 3201, bootloader 12,
  wifi, and a new
  Bluetooth coprocessor section.
- Integrity: the preamble CRC, the inner header CRC, all four section CRCs and
  the whole-file
  trailer CRC match; the sections are contiguous and every byte is accounted for
  ([container](01-container.md)).
- Provenance: fetched from Withings' firmware host with this unit's device
  client certificate; see
  [`../firmware-offer.md`](../firmware-offer.md). The SHA-1 in the offer matches
  the bytes.
- Application build banner: `2025-10-16 11:07:17+02:00 on psiclet-P15v` — the
  same build host as
  the WBS13 1311 image.

## Summary

The container holds four sections: a **main-MCU application** (ARMv7E-M Thumb,
load base `0x0`,
entry `0x15c98`, confirmed by reproducing the reset vector), a **16 KiB
bootloader** (version 12,
A/B banks with a gold factory-recovery fallback), a vendored **Broadcom WICED
Wi-Fi** blob, and a
vendored **Broadcom BCM43436S Bluetooth 5.2** blob. The main MCU is an **NXP
Kinetis** (inferred:
boot-ROM thunks at `0x1fff0000` and a `VLLS` low-power console command; no
part-number string).

The application is the richest scale front end in this catalog. It implements
a Withings cloud sync
client over picotls/Ed25519 TLS 1.3 to `wbs08-bs*.withings.net` (login/once
hash, session, measure
upload, firmware-update polling); a custom BLE "WPP" command/GATT service over
a Broadcom combo
chip; a Wi-Fi client with its own local HTTP setup server
(`/cgi-bin/wifi_connect` etc.); a DBLIB
key-value store over a CFS flash filesystem with A/B banks; a
display/screen/backlight subsystem
with an RRE font engine; a battery-charger/update gate driven by a Connection
Manager; a UART debug
shell with signed loadable plugins; and a **MAX30009** analog front end doing
**bioimpedance (BIA),
impedance plethysmography (IPG), electrocardiogram (ECG) with
atrial-fibrillation detection, and
pulse-wave-velocity / vascular-age** estimation. WBS08 is effectively the
union of the WBS13's
body-composition BIA and the WBS04 Cardio's ECG/PWV.

## Headline findings

- **Container**: fully parsed, every byte accounted for
  ([container](01-container.md)); a 44-byte
  outer preamble (size, version, app start/size/CRC and its own CRC-32) wraps a
  WBS13-style
  four-record TLV header, with a whole-file trailer CRC. A new variant, not
  recognised by
  DexaFix's `yowfirmware` (no WBS08 recipe exists).
- **Load base confirmed, not assumed**: the application's `0x0` base and
  `0x15c98` entry were
  verified by reproducing the reset vector from the vector table
  ([memory and boot](02-memory-and-boot.md)); the bootloader's `0x0` base is the
  standard
  flash-window default, a plausible but unconfirmed REA assumption.
- **No symbol table**: all 2,328/118 application/bootloader functions are
  `FUN_<addr>`; every
  subsystem attribution comes from strings, not symbols
  ([functions](functions.md)).
- **wifi is byte-identical to WBS13 1311 and WBS05S 171** — the same vendored
  Broadcom WICED
  image, shared across the newer product line ([Wi-Fi](06-wifi.md)).
- **A new Bluetooth section (container kind 14)**: a Broadcom **BCM43436S BT
  5.2** patch/config
  blob, replacing the ST "wireless" section the WBS13 carries
  ([Bluetooth/WPP](07-bluetooth-wpp.md)).
- **Full Body-Scan sensor suite**: the MAX30009 driver, ECG lead detection and
  afib, PWV and
  vascular age, and segmental BIA are all present
  ([measurement](10-measurement-ecg-bia.md)).
- **TLS 1.3 client (picotls) with Ed25519-only verification** and one
  compiled-in self-signed
  `CN=WBS08` Ed25519 model CA (230-byte DER at application offset `0xc84ba`,
  SHA-256
  `03c1e394…`) ([TLS](09-tls.md), [certificates](certificates/README.md)).

## Coverage

| Section | Functions | Written | Failed | External | Decompiled dir |
| --- | ---: | ---: | ---: | ---: | --- |
| application | 2,331 | 2,328 | 2 | 1 | `decompiled/application/` |
| bootloader | 119 | 118 | 0 | 1 | `decompiled/bootloader/` |
| wifi | — | — | — | — | none (opaque radio blob) |
| bluetooth | — | — | — | — | none (opaque radio blob) |

Every written function's SHA-256 matches its decompilation journal. See
[functions](functions.md).

## Document index

1. [`01-container.md`](01-container.md) — preamble, TLV header, section records,
   CRCs, byte
   accounting.
2. [`02-memory-and-boot.md`](02-memory-and-boot.md) — CPU/ISA, load bases, entry,
   boot-ROM window.
3. [`03-architecture.md`](03-architecture.md) — RTOS/libraries, subsystem map,
   call-graph overview.
4. [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) —
   bootloader states, A/B and
   gold recovery, the Connection Manager update path.
5. [`05-storage-and-flash.md`](05-storage-and-flash.md) — DBLIB, CFS, IFLASH, the
   A/B banks.
6. [`06-wifi.md`](06-wifi.md) — the vendored Broadcom WICED Wi-Fi blob.
7. [`07-bluetooth-wpp.md`](07-bluetooth-wpp.md) — the BCM43436S blob, the LWBT
   stack and the WPP
   service.
8. [`08-cloud-protocol.md`](08-cloud-protocol.md) — the Withings HTTP(S) sync
   client and the local
   Wi-Fi setup server.
9. [`09-tls.md`](09-tls.md) — picotls, Ed25519, the model CA, the chain verifier.
10. [`10-measurement-ecg-bia.md`](10-measurement-ecg-bia.md) — the MAX30009
    BIA/IPG/ECG/afib/PWV
    pipeline.
11. [`11-display-recognition-console-power.md`](11-display-recognition-console-power.md)
    — display,
    recognition, the plugin shell, power.
12. [`12-client-identity-extraction.md`](12-client-identity-extraction.md) — the
    per-device TLS
    client identity in DBLIB.
13. [`13-wbs13-comparison.md`](13-wbs13-comparison.md) — shared code and
    differences vs WBS13, and
    what a future DexaFix WBS08 port would reuse.
14. [`functions.md`](functions.md) — function inventory and coverage.
15. [`strings.md`](strings.md) — notable strings with offsets.

## Open questions

- The exact Kinetis part number and flash size are not established (no SVD or
  part-number string;
  the `0x1fff0000` boot-ROM thunks and `VLLS` are the only cues).
- The bootloader's true load base (`0x0` is the REA default, not independently
  verified the way the
  application's was).
- The exact `/once`/`/session` login-hash field assembly (named from strings,
  not traced to a
  single function).
- The internal version packing of the Bluetooth blob's `1018.1043`, and the MCU
  function that hands
  the radio blobs to the combo chip.
- Whether the X.509 chain walker enforces the certificate validity dates.
- The two application functions the decompiler could not lower (`0x18228`,
  `0x557b0`).

## Scope and reproducibility

The container map accounts for every byte; the section slices were compared
with the stock file.
Local sections were decompiled with REA (Ghidra 12.2) at load base `0x0`;
2,446 pseudocode files
matched their journal hashes. No firmware was executed and no device was
contacted. For the local
inventory procedure and artifact policy, see
[stock firmware analysis](../../../../developer/32-firmware-analysis.md).

## Extracted certificates

Certificates and public keys recovered from this image are collected in
[`certificates/`](certificates/README.md).

[Back to the firmware catalog](../../README.md).
