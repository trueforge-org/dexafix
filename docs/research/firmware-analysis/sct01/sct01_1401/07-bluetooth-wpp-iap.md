# Bluetooth — WPP and iAP2 — `sct01_1401_stock`

Observed from application strings; the BT controller firmware itself is the
opaque `bluetooth` section (`11-radio-coprocessors.md`).

## Two BLE link protocols (observed)

The Thermo exposes the **Withings WPP** GATT service and, for iOS, the **Apple
iAP2 (MFi)** accessory protocol — both over the same Broadcom radio.

### WPP (Withings wire protocol) over GATT

- Init / service: `bluetooth_wpp_init_cb`, `add wpp v3 RX/TX char (with CCCD)`,
  `ble_service_wpp_on_read_request`, `ble_service_wpp_on_read_done`,
  `)ble_gatt_restore_cccds: version mismatch` — a GATT service with RX/TX
  characteristics and CCCD notifications; **WPP v3**.
- Transport thread (observed `[BT_WPP]`): `Open ok` / `Close ok`, `Ready` /
  `Not ready`, `Link up` / `Link down`, `Device = %d Techno = %d`, `Link = %d`,
  `Send: %d` / `Sent packets %d`, `Frame too long: %d`, `rxpacket no mem !`,
  `skip packet, not ready`, `Continue/Stop thread`, `Thread killed`.
- GATT/host plumbing: `Attempt to set a length larger than the MTU of the link`,
  `[HCI] request rand. addr, but not supported !?`.

`Techno = %d` and `[BT_WPP] Iap ...` lines show the same WPP transport can run
over either plain BLE or the iAP link (`Techno` selects the bearer) — **inferred**.

### iAP2 (Apple MFi)

- Task/driver: `iAP2_Task`, `[iAP][ERROR] Cannot create IAP Task`,
  `[IAP] IAP Firmware Version : %i`, `[IAP] IAP Hardware Version : %i`,
  `[IAP] Product Firmware Version : %s`, `[IAP] Product Hardware Version : %s`,
  `iAP version %d`, `[iAP][ERROR] Transport not found`.
- MFi authentication: `Accessory_rf_certification`,
  `[IAP][ERROR] probleme d'envoi du certificat` (French: "problem sending the
  certificate") — the Apple MFi auth coprocessor certificate exchange.
- WPP-over-iAP bridge: `[BT_WPP] Iap init/failed/link up/link down`.

**Inferred**: on iOS the Withings app reaches the Thermo through iAP2 (MFi) and
tunnels WPP frames; on Android/other it uses the plain BLE WPP GATT service.

## Command dispatcher

A WPP command dispatcher clearly exists (RX characteristic → parse → act), but
with **no symbols** the individual `WPP_CMD_*` opcodes are not enumerable from
strings in this image (unlike some scale images). The dispatcher function(s) are
among the unnamed `FUN_*` reachable from `bluetooth_wpp_init_cb` /
`ble_service_wpp_on_read_request` — left to per-function pseudocode. **Observed**
that a WPP v3 RX/TX + CCCD service exists; the opcode table is **unknown** here.

## Setup over BT

`device_setup btconnect <reason>` (reasons: `user_request=0x01,
device_request=0x02, firmware_update=0x03`) and `device_setup listen` show the
device can be provisioned over BT as well as Wi-Fi (`08-wifi-setup.md`).

## Unknowns

- The WPP v3 opcode/command table (no symbols, no opcode strings).
- iAP2 message IDs handled.
- The MFi auth coprocessor part.
