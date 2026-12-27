# 08 — Bluetooth LE and the WPP command dispatcher

Static analysis. Strings from `sections/application.bin` (the BLE **host stack**
runs on the Cortex-M; the BCM4343 radio blob is `sections/bluetooth.bin`,
`10-wifi-bluetooth-coprocessors.md`).

## 1. BLE stack — observed

- GATT server with CCCD (notify/indicate) persistence:
  `[BLE][GATT] ble_gatt_save_cccds: save hdl=0x%02x%02x val=0x%02x%02x`,
  `ble_gatt_restore_cccds: restore …`, `version mismatch, expected %lu, got
  %lu`, `[BLE][GATT] value handle 0x%04x have cccd handle 0x%04x`,
  `Unexpected service type %04x`. (observed)
- Link events: `ATT RESPONSE TIMEOUT - HCI DISCONNECTING`, `BT_NOT_PAIRED_EVT`,
  `[BT] fallback ble`, `BLE_TYPE`, `[BLE] set data size to [%d]` (ATT MTU).
- Device address: `[Bluetooth] product mac = %02x:%02x:%02x:%02x:%02x:%02x`
  (off `0x65878`), `Bluetooth address 0x%x`. (observed)
- HCI/L2CAP debug console: `l2ping <bdaddr> [<count>]`, modes
  `up <mode> (0:NORMAL 1:MONITOR 2:PING 3:BLE NONCONN 4:NO LE START)`.

## 2. WPP — Withings Push Protocol v3 — observed

The BLE control channel is **WPP v3** over a custom GATT service with RX/TX
characteristics: `add wpp v3 RX/TX char (with CCCD)` (off near `0x657eb`),
`ble_service_wpp_on_read_request`, `ble_service_wpp_on_read_done`. (observed)

Dispatched WPP commands (from `[WPP] WPP_CMD_* received` strings):

| WPP command string | Purpose (inferred) |
| --- | --- |
| `WPP_CMD_PROBE` | identity / capability probe |
| `WPP_CMD_CONNECT_REASON` | why the phone connected |
| `WPP_CMD_FEATURE_MASK_GET` / `WPP_CMD_FEATURE_MASK_SET` | read/write device feature bitmask |
| `WPP_CMD_WSM_GENERAL_SETTINGS` (arg `%d`) | **WSM-family** general settings — names the product family (Sleep mat) |
| `WPP_CMD_SETUP_OK` | mark setup complete |
| `WPP_CMD_DEBUG_DUMP` | request a debug dump (`WPP_RAW_DATA_READ_NOT_SENT` default read mode) |
| `WPP_CMD_DISCONNECT` | tear down the link |

The presence of `WPP_CMD_WSM_GENERAL_SETTINGS` is firmware self-identification:
the command set is named for the **WSM** (Withings Sleep Mat) family, not a
scale (no `WBS`/weigh command). (observed)

## 3. Relation to DexaFix — observed

DexaFix's YOW/bridge work models the WPP protocol for scales
(`pkg/yow/bridge/proto`, design §6). WSM02 speaks the same WPP v3 framing
(RX/TX chars + CCCD, `WPP_CMD_PROBE`/`SETUP_OK`/`FEATURE_MASK_*`), which
corroborates the WPP command shape, but with sleep-mat-specific commands
(`WSM_GENERAL_SETTINGS`) rather than scale commands. WSM02 is not a YOW-supported
model and has no patch recipe (`01-container.md` §5).
