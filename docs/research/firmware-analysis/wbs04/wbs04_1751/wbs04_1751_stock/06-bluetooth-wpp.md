# 06 — Bluetooth, iAP and the WPP setup link

Two parts: (a) the **bluetooth** container section = a Broadcom controller patch
blob; (b) the host-side BT stack and the **WPP** setup protocol in the
application. App addresses = file offset + 0x4000; all strings **observed**,
dispatch flow **inferred** (stripped).

## Bluetooth section (controller blob)

`sections/bluetooth.bin` (17405 bytes) contains the single readable string
`BCM4343A1 UART 26 MHz wlbga_ref` — a **Broadcom BCM4343A1** Bluetooth controller
patch/firmware (HCI over UART, 26 MHz reference). It is **not** host code and has
**no `decompiled/` directory** (expected for a radio blob). This is the **older,
17405-byte** BT blob; WBS04 v2231 ships a different 35769-byte one
(`01-container.md` cross-check). The same 17405-byte blob
(`62eeee98…fd2348a64`) is documented in `pkg/yow/patch/patch.go` as WBS06 v551's
"Older BCM4343A1 Bluetooth payload".

## Host BT stack (application)

A lightweight Broadcom-style BT stack, task `lwbtThread` (`[LWBT]…`):

- **Bluetooth Classic + RFCOMM + SDP**: `rfcomm_input`, `[RFCOMM] close channel %d`,
  `[SDP CB] sdp_attributes_recv: RFCOMM channel: %d`, SDP service search for
  Android and iAP UUIDs (`[SDP CB] Trying new/default android UUID`, `Trying IAP
  UUID`).
- **SMP pairing / bonding**: `[SMPCB] smp_pairing_req`, `smp_find_bonding`,
  `smp_load_bonding: no db / bonding not found` — bonding is persisted (likely in
  DBLIB); pairing shows `DISP_BT_PAIRING` on the LCD.
- **Apple iAP / iAP2**: `iAP2_Task`, `[iAP] Connected/Not Connected/Error in iAP`,
  `is_iap_product %s`, `Accessory_rf_certification`, `[IAP][ERROR] probleme
  d'envoi du certificat` — the scale is an MFi accessory; iAP carries the WPP link
  to the iOS Health Mate app.

## WPP — the Withings setup/transport protocol

`bluetooth_wpp_init_cb` (@0x72620) and the `[BT_WPP]` tag drive the Withings
peripheral transport used by the companion app for setup and data:

- Link lifecycle: `[BT_WPP] Iap init`, `Iap link up/down`, `Open ok`, `Close ok`,
  `Ready` / `Not ready`, `Link = %d`, `Device = %d Techno = %d`, `Sent packets %d`,
  `rxpacket no mem !`, `skip packet, not ready`, `fallback ble` (`[BT] fallback
  ble`).
- Service identifier strings: `com.withings.wiScaleNG` (@0x7271f),
  `com.withings.wiScaleNG7`, `com.withings.wbs05.data` — the BLE/iAP service names
  (note the `wbs05` string is present even in this WBS04 image, shared code).
- The firmware-over-BT path (`[BT_UP]…`, `04-boot-and-firmware-update.md`) rides
  this link.

### WPP command dispatcher (observed command names)

A `wpp_thread` task (`[WPP] wpp_thread task created` @0x7b09d) receives packets
(`WPP_PKT_RCVD` @0x74307) and unpacks typed arguments (`[WPP] wpp_unpack_arg:
failed to unpack arg 0x%04X` / `arg 0x%04X not found` — args are **16-bit tagged
IDs**). The handled commands/types, recovered from log strings (app addr), are:

| WPP command / type | Addr | Purpose (inferred) |
| --- | --- | --- |
| `WPP_CMD_PROBE` | 0x7af2e | identity probe; reply JSON below |
| `WPP_CMD_CONNECT_REASON` | 0x7ac8b | why the app connected |
| `WPP_CMD_DISCONNECT` | 0x7ae5e | tear down link |
| `WPP_CMD_FEATURE_MASK_GET` / `_SET` | 0x7ae81 / 0x7aeaa | read/write the device feature mask (also `&feature_mask=%d` to cloud, `IE_FEATURE_MASK`) |
| `WPP_CMD_SETUP_OK` | 0x7af50 | setup complete |
| `WPP_CMD_DEBUG_DUMP` | 0x7aac9 | dump `raw_data` (modes `WPP_RAW_DATA_READ_ALL` / `_FROM_OLDEST` / `_FROM_TIMESTAMP` / `_NOT_SENT`) |
| `WPP_TYPE_IFSETTINGS_SET` | 0x7b206 | network interface settings |
| `WPP_TYPE_WIFI_ENABLE` | 0x7b242 | enable Wi-Fi |
| `WPP_WIFI_COUNTRY_SET` / `_GET` / `_DEL` | 0x7b278 / 0x7b2cf / 0x7b2ea | regulatory country code |
| `WPP_TYPE_SCALE_SESSION` → `process_cmd_scale_session` | 0x7b3b9 / 0x7b4fc | run a cloud scale session on the app's behalf |
| `WPP_TYPE_NULL` | 0x7b497 | keepalive/no-op |

Probe reply format (observed @0x79bfb):

```json
{"status":0,"body":{"probe_reply":{"name":"%s","mac":"%s","mfg_id":%u,"bl_version":%u,"soft_version":%u}}}
```

BLE GATT variant exists too (`ble_service_wpp_on_read_request/done`, `[BT]
fallback ble`). The exact **numeric opcodes** behind these names and the
argument-tag table were **not recovered** (no numeric table in strings); the names
above are observed, the opcode values are **unknown**.
