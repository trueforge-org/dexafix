# Bluetooth subsystem

Status: inferred from strings in the `application` section (host-side
Bluetooth stack) and the `bluetooth` container section (controller
payload). The `bluetooth` section itself carries no `decompiled/` directory
— it is a data/radio blob, confirmed by `evidence/sections.json`'s `kind:
"0x100003"` and the absence of a `008-decompile_all.json` step in
`evidence/bluetooth/` (unlike the three code sections).

## The controller

- `bluetooth` container section = BCM4343A1 Bluetooth "patch RAM"/HCD-style
  payload, 17,405 bytes, dated by reference-design string only: `' BCM4343A1
  UART 26 MHz wlbga_ref'` (observed, offset `0x62`, the only recoverable
  string in this blob). This is the "older" Bluetooth payload flagged by
  DexaFix's own `pkg/yow/patch/patch.go` `stockProfiles["WBS06"]` entry for
  this exact image's SHA-256 (version `0`, vs. the WBS06 v1181 baseline's
  presumably newer payload).
- Controller is reached over **HCI** (`hcicmd <ogf> <ocf> [<byte1> ...] Ex:
  hcicmd 0x03 0x03 (hci reset)`, `hcicmd2 <opcode> [<byte1> ...]`), with a
  console path to send raw HCI commands and print responses (`'Send HCI cmd
  ogf=%x ocf=%x (%d bytes of data)'`, `'HCI event: '`). `'[HCI]
  hci_event_input: Disconn has occurred'`, `'[HCI] Conn_hdl: 0x%x%x'`,
  `'[HCI] Reason: 0x%x %s'` show the host parses standard HCI
  connection/disconnection events; `'[HCI] request rand. addr, but not
  supported !?'` is a defensive log for an HCI command the host does not
  expect to need.
- Host-side BT bring-up mode is selectable: `'up <mode> (0:NORMAL
  1:MONITOR 2:PING 3:BLE NONCONN 4:NO LE START)'` — a console command to
  bring the controller up in different diagnostic modes, including a
  BLE-only non-connectable advertising mode (useful for production RF
  test).

## BLE GATT / SMP (security manager)

- A GATT server exposes at least one custom service with persisted CCCD
  (Client Characteristic Configuration Descriptor) state across reboots:
  `'ble_gatt_restore_cccds: ...'` / `'ble_gatt_save_cccds: ...'`, logging the
  saved/restored handle and value pairs (`'[BLE][GATT] ble_gatt_save_cccds:
  save hdl=0x%02x%02x val=0x%02x%02x'`).
- **WPP-over-BLE**: `'ble_service_wpp_on_read_done !?'` /
  `'ble_service_wpp_on_read_request !?'` — the same WPP command protocol
  used over Wi-Fi (`05-wifi.md`) has its own GATT characteristic/service
  binding over BLE, read on request.
- **Pairing/bonding (SMP)**: `'[SMP] pairing refused'`, `'[SMP] send
  pairing failed, reason=0x%02x'`, `'SMP: unhandled SMP code 0x%02x'`,
  `'[SMP] smp_ltk_req_ind: return neg reply'`, `'[SMP] the mac is NOT
  random resovable [sic]'` (random resolvable private address check),
  `'[SMPCB] smp_pairing_req: %s'`, `'[SMPCB] smp_find_bonding: not found'`
  / `'smp_load_bonding: no db'` / `'bonding not found'` — bonding keys are
  stored in the same small persistent DB used for Wi-Fi credentials
  (`05-wifi.md`'s "DBLib").
- Display feedback during pairing: `'DISP_BT_PAIRING'` (a screen state,
  `08-display.md`) and the event `BT_NOT_PAIRED_EVT`.
- `'[BT_UP] Disconnect and reboot!'`, `'[EVT] Disconnect and reboot'` — some
  BT failure paths are handled by a full device reboot rather than a
  controller-only reset.

## Classic Bluetooth / L2CAP

`'l2cap_process_sig: conn rsp, active pcb->state ==
W4_L2CAP_CONNECT_RSP'`, `'...cfg rsp, active pcb->state ==
L2CAP_CONFIG'` — an L2CAP signalling state machine exists independent of
GATT, consistent with the scale also supporting a classic-BT (SPP-style)
or iAP2 transport over Bluetooth; see the `[iAP]` tag in `03-architecture.md`
(`iAP2_Task`, MFi accessory protocol) which very likely rides over this
L2CAP/Classic path rather than BLE GATT.

## App identity strings (bundle IDs seen in the firmware)

- `com.withings.wiScaleNG` (offset `0x5e33c`)
- `com.withings.wbs05.data` (offset `0x6184f`)
- `com.withings.wiScaleNG7` (offset `0x61926`)

These are iOS/companion-app bundle identifiers the firmware checks or
advertises against (likely as part of the BLE/iAP2 service filter or the
`IdentifyToken` exchange, offset `0x615c3`) — **inferred** role, exact
usage not traced function-by-function. `advertise_key` (offset `0x6634a`)
is a further unexamined string suggesting a vendor-specific key is included
in the BLE advertisement payload; its purpose was not resolved.

## Open questions

- No GATT service/characteristic UUID table was recovered as a string
  (UUIDs are typically stored as raw bytes, not text) — the custom service
  UUID used for WPP-over-BLE is **unknown** from static strings alone.
- The exact relationship between the classic-BT/L2CAP path, `iAP2_Task`,
  and BLE GATT (whether they are three independent transports or two
  profiles sharing one radio session) was not confirmed by tracing the
  dispatcher function(s); this page documents what the strings establish,
  not a verified state-machine diagram.
