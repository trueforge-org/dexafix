# BLE: WPP command dispatcher, "WPPS" TLS-over-BLE, and pairing

Per the published product spec quoted in `docs/developer/21-more-withings-devices-plan.md`
(section 1), this device is "Wi-Fi … no Bluetooth after setup" — consistent with what the strings
below show: a full BLE stack and command set exists in the application image, used for onboarding
(and, per the strings, for a "bootstrap"/raw-data path), not as the device's primary runtime
transport the way BLE WPP is for the scale family.

## `WPP_CMD_*` — the command dispatcher

**Observed**, the full set of `WPP_CMD_*` names found in `evidence/application/bundle.json`:

| Command | Evidence context |
| --- | --- |
| `WPP_CMD_PROBE` | generic probe/discovery |
| `WPP_CMD_MTU_EXCH` | BLE MTU negotiation |
| `WPP_CMD_DISCONNECT` | explicit disconnect request |
| `WPP_CMD_REBOOT` | device reboot |
| `WPP_CMD_FACTORY_RESET` | factory reset (`"WPP_CMD_FACTORY_RESET\n"`) |
| `WPP_CMD_SETUP_OK` | marks onboarding/setup complete |
| `WPP_CMD_GATEWAY_MAC_GET` | reads the device's own gateway/MAC identity |
| `WPP_CMD_RAW_DATA` | raw sensor-data transfer over BLE (`"WPP_CMD_RAW_DATA\n"`; `WPP_CMD_DEBUG_DUMP: No read_mode specified -> using default value WPP_RAW_DATA_READ_NOT_SENT` names a `read_mode` concept for streaming raw pressure/sleep data over the same channel used for debug dumps) |
| `WPP_CMD_WUP_DEVICE_SET` | sets some "WUP" (Withings User Profile / Withings Unified Profile?) device association — name meaning **unconfirmed** |
| `WPP_CMD_ACCOUNT_SECRET_SET` | provisions an account secret onto the device during pairing |
| `WPP_CMD_BOOTSTRAP_REBOOT` / `WPP_CMD_BOOTSTRAP_REDIRECT` | part of a "bootstrap" flow, likely redirecting the device to a different cloud endpoint/environment during provisioning |
| `WPP_CMD_CONNECT_REASON` | reports why the device connected (`"connect_reason: %d"`) |
| `WPP_CMD_WSM_GENERAL_SETTINGS` | **device-specific**: the literal `WSM` substring inside this command name independently corroborates the `WSM02` product-line identification in `README.md` — this is the application itself naming a command after its own product family, not an external label applied by this review |

This command set overlaps (`PROBE`, `DISCONNECT`, `REBOOT`, `FACTORY_RESET`, `RAW_DATA`) but is not
identical to the scale family's `WPP_CMD_*` set documented for `WBS04` — no body-composition or
weight-calibration command names appear here, consistent with `README.md`'s identification.

## GATT / pairing

**Observed**:

- `"add Bonding char"`, `[SMPCB] smp_pairing_req`, `[SMP] pairing failed - reason=0x%02x`,
  `[SMP] pairing refused`, `BT_PINCODE_DISPLAY_EVT`, `BT_PINCODE_VERIF_SUCCESS_EVT` — a standard
  BLE SMP (Security Manager Protocol) pairing flow with a displayed PIN code, plus bonding-record
  persistence (`ble_gatt_save_cccds`/`ble_gatt_restore_cccds`, with a versioned on-flash format:
  `"ble_gatt_restore_cccds: version mismatch, expected %lu, got %lu"`).
- `[ble_wpp_adv] Advertise hash = 0x…`, `[ble_wpp_adv] Advertise mac = %02x:...` — the device
  advertises a hash and its MAC address in its BLE advertisement data, letting a setup
  app/bridge identify the right device before connecting.
- No specific GATT service/characteristic **UUID** literal was found in this image's strings (the
  `rworne/withings-ble-protocol-study`-reported characteristic `00000005` for newer TLS-over-BLE
  devices, cited in `docs/developer/21-more-withings-devices-plan.md`, is **not confirmed** to be
  the same one this device uses — it was not found as a literal string here, which is expected
  since UUIDs are usually defined as binary constants, not strings).

## "WPPS" — TLS 1.3 carried over BLE

**Observed**, a notable finding for this device: the application links the same picotls-based TLS
1.3 stack documented in `06-tls.md` into a "WPPS" (WPP **S**ecure) layer that runs over the BLE WPP
transport, not only over Wi-Fi/HTTPS:

- `"[BLE_WPPS] bluetooth_le_wpps_start !bt_ctx or DISCONNECTING"`, `"[BLE_WPPS] Concurrent
  wpp-wpps"`, `"[BLE_WPPS] Device = %d, Techno = %d"`, `"[BLE_WPPS] Link = %d"` /
  `"[BLE_WPPS] Link down"`, `"[BLE_WPPS] Open ok"` / `"[BLE_WPPS] Close ok"`,
  `"[BLE_WPPS] Ready"` / `"[BLE_WPPS] Not ready"`, `"[BLE_WPPS] Send %d bytes"`, `"[BLE_WPPS]
  Thread killed"` — a dedicated thread manages the BLE-WPPS link lifecycle, distinct from the
  plain (unencrypted) BLE WPP path implied by `"[BLE_WPPS] Concurrent wpp-wpps"` (naming both
  "wpp" and "wpps" as concurrent, i.e. two parallel command channels, one secured and one not).
- `"[WPPS] Handshake started"` / `"[WPPS] Handshake success"` / `"[WPPS] Handshake error"` /
  `"[WPPS] Handshake failed"`, `WPPS_HANDSHAKE_SUCCESS_EVT`, `"[WPPS] deinit_tls"`,
  `"[WPPS] FRAGFsmOpen success"` (a fragmentation state machine for carrying TLS records over
  BLE's small MTU), `"[WPPS] Drop WPP: %s"`.

**This is new information relative to this repository's own `docs/developer/21-more-withings-
devices-plan.md`** (section 10.4), which stated for `WSM02`: *"no exact certificate-validation
policy… was stated in what this page could read"* and treated TLS-over-BLE as something only
*newer* devices (BeamO, Body Scan 2) were confirmed to have, with the applicability to this older
mat **unconfirmed**. This firmware-level static analysis now shows the **same WPPS/picotls
mechanism is present in the `v6201` stock image itself** — a firmware fact, not a protocol capture,
so it does not by itself confirm what a live device negotiates, but it moves "does WSM02 have
TLS-over-BLE" from unconfirmed to **observed as present in the code**, pending confirmation from
an actual BLE capture (out of scope for this static pass).

## Open questions

- The GATT service/characteristic UUIDs actually used (not found as literal strings).
- Whether the "plain wpp" and "wpps" channels mentioned together in `"[BLE_WPPS] Concurrent
  wpp-wpps"` are two separate GATT characteristics or one multiplexed one.
- Whether `WPP_CMD_WUP_DEVICE_SET`'s "WUP" refers to Withings' Data Hub product (`WUP01`, listed in
  `AGENTS.md`'s overview of other Withings products) or something unrelated — not traced further.
