# WBS08 3201 — Body Scan

The WBS08 is a Withings smart scale (Body Scan): a weighing scale with a
bioimpedance and electrocardiogram front end. This entry describes the
stock 3201 image; it is not a hardware test. DexaFix supports the WBS08
wire protocol and ships the DexaFix recipes `3201/df1` (TLS verifier
bypass) and `3201/df2` (also BLE owner host); see the [YOW
design](../../../../developer/12-yow-design.md) and [stock TLS
verification](../../../../developer/31-stock-tls-verification.md#wbs08-body-scan-stock-3201).
This is static research of the stock image, and nothing from the image
was executed.

- File: `wbs08_3201_stock.bin`
- Image size: 1,325,892 bytes
- SHA-256: `35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784`
- Format: a Withings TLV container with a 44-byte outer preamble and a
  whole-file trailer CRC around a WBS13-style four-record header;
  application 3201, bootloader 12, wifi, and a new Bluetooth coprocessor
  section.
- Integrity: the preamble CRC, the inner header CRC, all four section
  CRCs and the whole-file trailer CRC match; the sections are contiguous
  and every byte is accounted for ([container](01-container.md)).
- Provenance: fetched from Withings' firmware host with this unit's
  device client certificate; see
  [`../firmware-offer.md`](../firmware-offer.md). The SHA-1 in the offer
  matches the bytes.
- Application build banner: `2025-10-16 11:07:17+02:00 on psiclet-P15v` —
  the same build host as the WBS13 1311 image.

## Summary

The container holds four sections: a **main-MCU application** (ARM
Cortex-M, read as Thumb; reset word `0x00015C99`, which points at section
offset `0x11C98` if linked at `0x4000`), a **16 KiB bootloader**
(version 12, A/B banks with a gold recovery path), a vendored **Broadcom
WICED Wi-Fi** blob, and a vendored **Broadcom BCM43436S Bluetooth 5.2**
blob. The application link base is favored to be `0x4000` (1,174 aligned
pointers to printable strings, versus 39 at zero); the exact MCU and the
bootloader's base are not established
([memory and boot](02-memory-and-boot.md)).

The application is a full-featured scale front end. It implements a
Withings cloud sync client over a picotls TLS 1.3 client to
`wbs08-bs*.withings.net` (login/once hash, session, measure upload,
firmware-update polling); a custom BLE "WPP" command/GATT service over a
Broadcom combo chip; a Wi-Fi client with its own local HTTP setup server
(`/cgi-bin/wifi_connect` etc.); a DBLIB key-value store over a CFS flash
filesystem with A/B banks; a display/screen/backlight subsystem with an
RRE font engine; a battery-charger/update gate driven by a Connection
Manager; a UART debug shell with loadable plugins; and a **MAX30009**
analog front end doing **bioimpedance (BIA), impedance plethysmography
(IPG), electrocardiogram (ECG) with atrial-fibrillation detection, and
pulse-wave-velocity / vascular-age** estimation.

## Headline findings

- **Container**: fully parsed, every byte accounted for
  ([container](01-container.md)); a 44-byte outer preamble (size,
  version, app start/size/CRC and its own CRC-32) wraps a WBS13-style
  four-record TLV header, with a whole-file trailer CRC. A new variant,
  which DexaFix's `yowfirmware` recognises, with the
  [`WBS08/3201/df1` and `WBS08/3201/df2`](09-tls.md) recipes.
- **Link base**: the reset and string-pointer evidence favors `0x4000`;
  the earlier zero-base pass is kept locally as superseded. A full
  re-decompilation at `0x4000` yielded 3,319 functions with no failures
  ([functions](functions.md)).
- **No symbol table**: all application and bootloader functions are
  `FUN_<addr>`; subsystem attribution comes from strings, not symbols.
- **wifi is byte-identical to WBS13 1311 and WBS05S 171** — the same
  vendored Broadcom WICED image, shared across the newer product line
  ([Wi-Fi](06-wifi.md)).
- **A new Bluetooth section (container kind 14)**: a Broadcom
  **BCM43436S BT 5.2** patch/config blob, replacing the ST "wireless"
  section the WBS13 carries ([Bluetooth/WPP](07-bluetooth-wpp.md)).
- **Full Body-Scan sensor suite**: the MAX30009 driver, ECG lead
  detection and afib, PWV and vascular age, and segmental BIA are all
  present ([measurement](10-measurement-ecg-bia.md)).
- **Impedance frequencies**: a weigh-in measures 11 frequencies up to
  250 kHz and keeps four. The driver also knows the 500 and 800 kHz of
  the Body Scan 2, and a stock console command measures them; a weigh-in
  does not ([comparison with the WBS15](18-wbs15-comparison.md)).
- **Shared code with WBS13**: 123 of 1,123 eligible WBS13 function
  bodies match byte-for-byte (11.49% of eligible bytes), and 77.43% of
  printable strings of 8 characters or more are shared
  ([WBS13 comparison](13-wbs13-comparison.md)).
- **TLS**: picotls with Ed25519 diagnostics, TLS 1.3 key-schedule
  labels, a `[CRTVFY]` chain verifier and one compiled-in self-signed
  `CN=WBS08` Ed25519 model CA (230-byte DER at application offset
  `0xc84ba`, SHA-256 `03c1e394…`) ([TLS](09-tls.md)).

## Coverage

| Section | Functions | Written | Failed | External | Decompiled dir |
| --- | ---: | ---: | ---: | ---: | --- |
| application (`0x4000`) | 3,320 | 3,319 | 0 | 1 | `decompiled/application/` |
| bootloader (`0x0`, assumed) | 119 | 118 | 0 | 1 | `decompiled/bootloader/` |
| wifi | — | — | — | — | none (opaque radio blob) |
| bluetooth | — | — | — | — | none (opaque radio blob) |

Every written function's SHA-256 matches its decompilation journal. See
[functions](functions.md).

## Document index

1. [`01-container.md`](01-container.md) — preamble, TLV header, section
   records, CRCs, byte accounting.
2. [`02-memory-and-boot.md`](02-memory-and-boot.md) — vectors, link-base
   evidence, MCU clues, boot cues.
3. [`03-architecture.md`](03-architecture.md) — tasks and libraries,
   subsystem map.
4. [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) —
   bootloader states, A/B and gold recovery, the Connection Manager
   update path.
5. [`05-storage-and-flash.md`](05-storage-and-flash.md) — DBLIB, CFS,
   IFLASH, the A/B banks.
6. [`06-wifi.md`](06-wifi.md) — the vendored Broadcom WICED Wi-Fi blob.
7. [`07-bluetooth-wpp.md`](07-bluetooth-wpp.md) — the BCM43436S blob,
   the LWBT stack and the WPP service.
8. [`08-cloud-protocol.md`](08-cloud-protocol.md) — the Withings HTTP(S)
   sync client and the local Wi-Fi setup server.
9. [`09-tls.md`](09-tls.md) — picotls, TLS 1.3 labels, the model CA,
   the chain verifier.
10. [`10-measurement-ecg-bia.md`](10-measurement-ecg-bia.md) — the
    MAX30009 BIA/IPG/ECG/afib/PWV pipeline.
11. [`11-display-recognition-console-power.md`](11-display-recognition-console-power.md)
    — display, recognition, the plugin shell, power.
12. [`12-client-identity-extraction.md`](12-client-identity-extraction.md)
    — the per-device TLS client identity in DBLIB.
13. [`13-wbs13-comparison.md`](13-wbs13-comparison.md) — shared code and
    differences vs WBS13, and what a future DexaFix WBS08 port would
    reuse.
14. [`14-function-map.md`](14-function-map.md) — the application functions
    behind each subsystem, the WBS08↔WBS13 pairing and a concrete port
    plan.
15. [`15-network-endpoints.md`](15-network-endpoints.md) — every host,
    path and action it connects to, the HTTP transport framing, and the
    WBS13 parity.
16. [`16-ota-firmware-update.md`](16-ota-firmware-update.md) — the OTA
    and firmware-URL-fetch flow, with WBS13 parity and DexaFix reuse.
17. [`17-ecg-signal-protocol.md`](17-ecg-signal-protocol.md) — a
    function-level trace of the ECG result (`/measure action=store`)
    and signal (`/v2/signal`) requests: exact reply shape, deletion
    behaviour on every outcome including a `503`, the signal's wire
    layout, and where two independent passes still disagree.
18. [`18-wbs15-comparison.md`](18-wbs15-comparison.md) — the differences
    from the Body Scan 2, and whether its extra impedance frequencies
    can be enabled.
19. [`functions.md`](functions.md) — function inventory and coverage.
20. [`strings.md`](strings.md) — notable strings with offsets.

## Open questions

- The exact MCU and flash size are not established; the register
  addresses and the RAM range point to an NXP Kinetis K part ([MCU
  clues](02-memory-and-boot.md#mcu-clues)).
- The accuracy and drive current of the impedance front end above
  250 kHz ([what to test
  first](18-wbs15-comparison.md#before-anyone-builds-it)).
- The bootloader's true link base (`0x0` is the standard flash-window
  default, not independently verified), and how the boot path maps the
  application at `0x4000`.
- The meaning of the bootloader's external target `0x1fff0810`.
- The exact `/once`/`/session` login-hash field assembly (named from
  strings, not traced to a single function).
- The internal version packing of the Bluetooth blob's `1018.1043`, and
  the MCU function that hands the radio blobs to the combo chip.
- Whether the stock path enforces the server hostname or the certificate
  validity dates.
- Whether the 123 byte-identical function bodies with WBS13 share
  behavior on the WBS08; raw identity alone does not prove it.
- Which two of the four uploaded ECG channels, if any, are clinical
  leads II and III: two independent traces of the same functions read
  this differently ([ECG/signal protocol](17-ecg-signal-protocol.md)).
- The electrode polarity and gain-to-millivolt conversion of the ECG
  front end; `621` (the only observed gain constant) is unconfirmed as
  counts per millivolt.

## Scope and reproducibility

The container map accounts for every byte; the section slices were
compared with the stock file. Local sections were decompiled with REA
(Ghidra 12.2) at application base `0x4000` and bootloader base `0x0`;
3,437 pseudocode files matched their journal hashes at the end of the
`0x4000` pass. No firmware was executed and no device was contacted. For
the local inventory procedure and artifact policy, see
[stock firmware analysis](../../../../developer/32-firmware-analysis.md).

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- model CA (not kept)

[Back to the firmware catalog](../../README.md).
