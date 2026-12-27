# Subsystem: Wi-Fi/Bluetooth combo-chip firmware (the `wifi` and `bluetooth` sections)

This page documents the two radio co-processor payloads themselves (as opposed to the main
MCU's driver/protocol code for them, covered in `05-network-protocol.md` and
`07-bluetooth-wpp.md`).

## `wifi` section — Broadcom/Cypress WLAN ucode

**Observed** strings from `sections/wifi.bin`:

```
43430a1-roml/sdio-g-pool-p2p-idsup-idauth-pno-pktfilter-keepalive-aoe-lpc-swdiv-srfast-fuart
Version: 7.45.45.17 CRC: 7fde6310 Date: Sun 2016-06-19 22:42:14 PDT Ucode Ver: 1043.2079 FWID: 01-f3ac5915
```

Decoded:

- `43430a1` names the chip revision — **BCM43430A1** (the single-band 2.4 GHz Wi-Fi half of a
  Broadcom/Cypress Wi-Fi+BT combo chip; pairs naturally with the `bluetooth` section's
  `BCM4343A1` identification below — `43430` and `4343` are the WLAN and combo-die names for the
  same chip family).
- `roml/sdio` — this is a **ROM-extension ("roml") image delivered over SDIO**, i.e. the firmware
  that patches/extends the chip's internal mask ROM, loaded by the host (this scale's main MCU)
  into the WLAN chip's own RAM at init, not code the main MCU executes directly. This explains
  why REA found an ARMv7-M-shaped vector table (the WLAN chip's own internal ARM core has one)
  with `base_address 0x0`/SP `0x0` that made no sense as a *main-MCU* boot image in
  `02-memory-and-boot.md` — it is a different CPU's address space, and SP `0x0` in particular
  reads as "not meaningfully populated from this truncated 1024-byte vector-table probe" for a
  ROM-extension blob rather than a true from-reset image.
- Capability flags visible in the same build string: `idsup`/`idauth` (identity
  suppress/authentication for some power-save idle mode), `pno` (Preferred Network Offload —
  background scanning for known SSIDs while the host sleeps), `pktfilter`, `keepalive`, `aoe`
  (ARP Offload Engine), `lpc` (low power consumption), `swdiv` (software antenna diversity),
  `srfast`, `fuart` (full UART, relevant to the companion BT core sharing the die).
- Build: 2016-06-19, firmware 7.45.45.17, ucode 1043.2079, FWID `01-f3ac5915` — this is a
  third-party (Broadcom/Cypress) binary blob **vendored** into the Withings image, not Withings'
  own code; version strings place it as a mid-2016-era WLAN firmware release for this chip.
- `GSPI Dword Mode enabled` — confirms SDIO/gSPI as the host-to-chip transport, matching `roml/
  sdio` above.
- Driver IOVar-style strings also appear here that are shared with the host-side strings in
  `05-network-protocol.md` (`bsscfg:*`, `roamoffl_bssid_list`, `pfn_add_swc_bssid`,
  `rssi_pwrdn_disable`), because the host driver and the chip firmware agree on the same IOVar
  namespace — these are config knobs, not new protocol surface, and are not catalogued further
  here.

## `bluetooth` section — Broadcom BCM4343A1 BT patch

**Observed**, the entire identifiable content of this 35769-byte section is one string:

```
0BCM4343A1 UART 26 MHz Withings WSM02 BT4.2-0119
```

This is a **Bluetooth "patch" (HCI download) image** for the combo chip's BT core: `BCM4343A1`
(chip), `UART 26 MHz` (the BT core's host transport and crystal frequency — UART rather than the
WLAN core's SDIO), `Withings WSM02` (a Withings-specific board/customer id baked into the patch
build), `BT4.2` (Bluetooth 4.2, consistent with the BLE-only/BT4.2 feature set seen in
`07-bluetooth-wpp.md` — no BT5 strings anywhere), `0119` (patch build id).

`inspect_firmware_architecture_candidates` found **no** qualifying Cortex-M vector table in this
section (`cortex-m-vector-table: no_match`) despite ARM-Thumb instruction-shaped bytes being the
leading signature-census match (184 hits, `arm-thumb-le`) — consistent with a standard Broadcom
HCI "minidriver" patch format, which is a sequence of HCI vendor-specific commands/launch
instructions wrapping small code fragments, not a flat relocatable image with its own reset
vector at a fixed offset. That is why `decompiled/bluetooth/` does not exist (per the brief, data/
radio-blob sections are expected to have none) and why this section is treated here as an opaque,
vendored radio blob, documented by its one identifying string rather than by function.

## Relationship to the application

Both blobs are **not possible to execute "in place"** from the main MCU's perspective; the
application (per `04-boot-and-update.md`/`05-network-protocol.md`) is expected to push them to the
combo chip at init over SDIO (`wifi`) and UART (`bluetooth`) respectively. The exact application
function(s) that perform this download were not located among the 2800 application functions in
this review pass — see Open questions.

## Open questions

- The main-MCU function(s) that transfer `wifi.bin`/`bluetooth.bin` to the combo chip (not
  located in this pass; likely candidates are near the Wi-Fi/Bluetooth shell command handlers
  named in `05-network-protocol.md`/`07-bluetooth-wpp.md`).
- Whether the WLAN firmware (2016-06-19) and the BT patch (`0119`) have ever been updated across
  WBS04 firmware versions, or are fixed for the model's lifetime — not compared against another
  WBS04 version in this pass.
