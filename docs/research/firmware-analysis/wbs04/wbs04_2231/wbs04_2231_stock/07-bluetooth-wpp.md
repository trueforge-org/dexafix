# Subsystem: Bluetooth command dispatcher (WPP) and BLE/GATT

**Observed** from `strings` on `sections/application.bin` (the main-MCU application, which hosts
the WPP protocol logic; the separate `bluetooth` *section* is only the BCM4343A1 radio-chip
firmware blob it talks through — see `03-architecture.md`).

## WPP command set (BLE control channel)

Commands named directly as `WPP_CMD_*` constants/log strings:

| Command | Note |
| --- | --- |
| `WPP_CMD_CONNECT_REASON` | Why the phone app connected. |
| `WPP_CMD_DISCONNECT` | Explicit disconnect. |
| `WPP_CMD_PROBE` | Reachability/handshake probe (parallels the cloud `action=probe`). |
| `WPP_CMD_MTU_EXCH` | MTU exchange (BLE ATT MTU negotiation). |
| `WPP_CMD_FEATURE_MASK_GET` / `WPP_CMD_FEATURE_MASK_SET` | Read/write a device feature-mask (same `feature_mask=%d` parameter seen in the cloud login query in `05-network-protocol.md`). |
| `WPP_CMD_EVENTS_GET_V2` / `WPP_CMD_EVENTS_DEL` | Pull/clear queued device events over BLE (local alternative to a cloud round-trip). |
| `WPP_CMD_SETUP_OK` | Marks first-time setup complete. |
| `WPP_CMD_WUP_DEVICE_SET` | Sets a "wake-up" device association (likely which associated phone/app can wake it). |
| `WPP_CMD_REBOOT` | Remote reboot. |
| `WPP_CMD_DEBUG_DUMP` | Debug dump, with a `read_mode`/`WPP_RAW_DATA_READ_NOT_SENT` default. |
| `WPP_CMD_ACCOUNT_SECRET_SET` | Provisions an account secret over BLE (pairing step feeding the cloud login's `auth`/`hash`). |
| `WPP_CMD_APP_CAPABILITIES` | Phone app reports its capabilities. |
| `WPP_CMD_CUSTO_SCREEN_SET` | Sets custom screen/UI content from the app. |
| `process_cmd_scale_session` | Log line around dispatching scale-session-related commands (name suggests it starts a cloud session as a side effect of a BLE command, tying WPP to `05-network-protocol.md`). |

This matches the brief's "Bluetooth command dispatcher and its commands" lead directly — WPP is
that dispatcher, confirmed by name (`WPP_CMD_...`) rather than only inferred.

## GATT / BLE link layer

- `"[BLE][GATT] ble_gatt_restore_cccds: restore hdl=0x%02x%02x val=0x%02x%02x"` /
  `"[BLE][GATT] ble_gatt_save_cccds: save hdl=0x%02x%02x val=0x%02x%02x"` — the device persists
  GATT Client Characteristic Configuration Descriptor (CCCD, i.e. notify/indicate enable) state
  across reboots/reconnects, with its own small versioned buffer format
  (`"version mismatch, expected %lu, got %lu"`, `"buffer too small"`, `"buffer not read
  completely"`).
- `"add wpp v3 RX/TX char (with CCCD)"` — the custom WPP GATT service exposes (at least) one
  RX and one TX characteristic with CCCD, i.e. a classic vendor-defined "serial over BLE"
  characteristic pair carrying the `WPP_CMD_*` protocol above, versioned (`v3`).
- `"[SDP CB] Trying default android UUID"`, `"[SDP CB] Trying IAP UUID"`, `"[SDP CB] Trying new
  android UUID"` — **Bluetooth Classic SDP** probing of known profile UUIDs for Android's default
  SPP-like service and Apple's iAP (iPod Accessory Protocol), i.e. the device also tries Bluetooth
  Classic association for phones that need it, separate from the primary BLE/WPP path.
- `"[bluetooth_le] Advertise bdaddr type = %d"`, `"Bluetooth adv params: GENERAL_DISC_MODE"` /
  `"LIMITED_DISC_MODE"`, `"[bluetooth_le] Random addr will be %s MAC address: ..."`,
  `"[Bluetooth] product mac = %02x:%02x:%02x:%02x:%02x:%02x"` — standard BLE advertising
  configuration, with an option for a random (vs. the fixed "product mac") advertising address.

## Open questions

- The WPP command IDs (numeric opcodes) and their payload layouts were not extracted — only the
  symbolic names the firmware itself logs.
- Exact relationship between `WPP_CMD_ACCOUNT_SECRET_SET` and the `auth`/`hash` fields of the
  cloud login query was not traced to shared storage/a specific function in this pass.
