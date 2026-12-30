# WSM02 6201 — Sleep / Sleep Analyzer

The WSM02 is an under-mattress sleep sensor, not a weighing scale. Its
application converts pressure readings to mmHg, processes sleep records
and formats summaries and time series for upload. This entry describes
the stock image and separate owner-reported BLE observations. It does
not establish full DexaFix setup or sync support.

- File: `wsm02_6201_stock.bin`
- Image size: 914,360 bytes
- SHA-256: `d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3`
- Format: legacy four-section container; application 6201, bootloader 6.
- Integrity: all seven CRC-32 checks match (header, record table, four
  section ranges including padding and whole-file trailer).

## Findings

- [Sleep uploads](05-network-protocol.md): the `maint` type 1 formatter
  produces a summary. Type 4 produces CSV rows, including sleep stage
  before and after revision. `v2/measure` has a separate time-series path.
  The page also records the service-host redirect setting, HTTP request
  formats and session response fields.
- [BLE setup](07-ble-setup.md): the application can build two GATT layouts.
  One has a model-specific WPP characteristic. The other registers WPP
  and WPPS separately. An unassociated 6201 mat
  exposed this second layout and answered both identity probes on WPP.
  [Compare the two mats](11-bridge-research.md#two-mat-comparison). The 6201-specific WPP
  command table and the WPPS/TLS-gated bootstrap redirect are listed there.
- [Measurement](08-measurement-display-power.md): the mat performs local
  numerical processing. Two high-entropy regions are coefficient matrices.
  The [other two windows](06-tls.md) overlap code and standard tables.
  None of these windows is evidence of a credential.
- [Memory and reset](02-memory-and-boot.md): absolute pointers support a
  zero-linked loader and an application linked at `0x4000`. Both apparent
  external targets fall inside initialized RAM.
- [Update](04-boot-and-update.md): the application compares a staged
  digest. A general WsLib status label does not establish a firmware
  signature policy.
- [Bluetooth research with the Go bridge](11-bridge-research.md): use the
  debug dump, scan and probe paths, identify the GATT layout and decide
  which bridge changes to make before provisioning.
- [DexaFix support requirements](10-dexafix-support-requirements.md):
  the two candidate integration routes (stock redirect or patched
  firmware), and what the 6201 firmware, its update path, BLE setup,
  sync protocol and current DexaFix code require before the sleep mat
  can be supported locally.
- [Radio images](09-wifi-bluetooth-coprocessors.md): the WLAN image is
  identical to [WSM02 1531](../1531/README.md). The Bluetooth stream is
  different and parses into 141 records with no trailing bytes.

## Scope and reproducibility

The [container map](01-container.md) accounts for every byte. Each local
section was compared with the corresponding slice of the stock file.
[Function coverage](functions.md) records the retained REA/Ghidra exports:
4,033 pseudocode files matched their journal hashes. One Wi-Fi function
has a complete local instruction decode but no successful decompilation.
The [architecture notes](03-architecture.md) and [string index](strings.md)
distinguish library evidence from behavior traced through code.

The exact MCU part, physical flash alias, bed-side recognition, mapping
of every numerical output to a sleep metric and live server behavior
remain unconfirmed. The offline image analysis did not execute firmware. The
separate macOS observations cover Bluetooth, not Wi-Fi or flashing.
For the local inventory procedure and artifact policy, see
[stock firmware analysis](../../../../developer/32-firmware-analysis.md).

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- model CA (not kept)
