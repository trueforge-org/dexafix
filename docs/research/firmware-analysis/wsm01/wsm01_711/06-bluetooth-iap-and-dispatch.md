# 06 — Bluetooth, iAP/MFi and the WPP command dispatcher (wsm01_711_stock)

Static analysis. Offsets are `application.bin` offsets; VA = offset + `0x4000`.
The host-side link is **inferred** from strings; low-level HCI runs on the external
BT controller, whose own radio firmware is not among the carved sections. The
carved `bluetooth` section is the **MCU bootloader** (now decompiled — see the
subsection below). (observed / inferred)

## Link stack (observed)

- **Bluetooth host + ATT server** in the application: `[ATT]` strings
  (`att_read_by_group_type_resp: handle = 0x%.4x …`, offset `0x31904`;
  `send_read_by_type_resp Could not allocate…`). This is a GATT/ATT server, so
  the mat is a **BLE peripheral**.
- **eHCILL** low-power UART transport to the BT controller: `[EHCILL]`
  (`HCILL_GO_TO_SLEEP_IND/ACK`, `HCILL_WAKE_UP_IND/ACK`, offset `0x322BF`+).
- The `bluetooth` section (12288 B, kind `0x100004`, base VA `0x0`) is **not** the
  BLE host stack — it is the **MCU bootloader** image (see the subsection below).
  It is byte-identical to wsm01_1231's `bluetooth` section (SHA-256
  `085c31ae1e3b1ed9b223d57c60bbe45bd67654ab1032d1d65d98367d6716c806`), so its
  decompile (79 functions) was **reproduced from that identical section** by dedup
  (`evidence/bluetooth/copied-from.txt`) rather than re-run here; the analysis
  mirrors wsm01_1231's `bluetooth`. (observed)

## The `bluetooth` section — MCU bootloader (observed)

Despite the `bluetooth` kind label, this 12 KiB section is the **resident MCU
bootloader**, confirmed by its own strings (`sections/bluetooth.bin`):

| Offset (bt.bin) | String |
| --- | --- |
| `0x2529` | `BOOTHELLO` |
| `0x2533` | `******** FIRST BOOT ********` |
| `0x2551` | `[Withings] Bootloader version` |
| `0x2570` | `[Withings] Compile date : Thu Aug 21 13:49:44 CEST 2014 on fdusanter-Precision-M4600` |
| `0x25C6` | `******** UPDATE BOOT 1 ********` / `… BOOT 2 ********` |
| `0x24F5` | `sensor` / `flash` / `valve_cpu` / `Cannot open flash` |

The compile date (Aug 2014) and builder (`fdusanter`) differ from the application
(`ryang/trunk`), so this bootloader is an older, separately-built, shared image.
Its decompile (`decompiled/bluetooth/`) has **79 functions**, all `status:"written"`
(0 failed), with only the entry (`0x0EDC`) and 11 `thunk_*` veneers named; function
addresses span VA `0x410`–`0x2448` (base `0x0`). It is the first-stage code that
validates and jumps to the application at VA `0x4000`, and participates in the
`[FLASHBL]`/`fwblk` bootloader-update path (see `07-firmware-update-and-bootloader.md`).
Individual leaf functions are **unknown** by name (stripped). (observed / inferred)

This mirrors the wsm01_1231 finding (its `06-*.md`, read as a cross-reference,
reaches the same conclusion from the same bytes). Note that the BLE/ATT/iAP host
stack described in the rest of this page is in the **application** section, not in
this bootloader section. (observed)

## Apple iAP / MFi (observed)

The mat speaks the **Apple iAP accessory protocol** over the BLE link
(`Wireless iAP`, offset `0x321D4`). Extensive `[iAP]` state machine:

- IDPS / identification: `IdentifyDeviceLingoes`, `[iAP] IDPS OK. Please start
  Authentication`, `SetFIDTokenValues`, `RetFIDTokenValuesACKs`.
- **Authentication**: `RetDevAuthenticationInfo`, `RetDevAuthenticationSignature`,
  `GetDevAuthenticationSignature`, `AckDevAuthenticationStatus`.
- Certificate / accessory checks: `Certificate is invalid`,
  `Certificate permissions are invalid`, `Invalid accessory resistor ID value`,
  `Accessory not grounded` (offsets `0x34201`, `0x352D4`, `0x35300`).
- Wi-Fi handoff: `RequestWifiConnectionInfo`, `Badly formated WifiConnectionInfo`
  — the iOS app passes Wi-Fi credentials to the mat over iAP.

The MFi **certificate and private key live in an external authentication
coprocessor** (the "accessory resistor ID" / challenge/signature exchange), not in
this firmware. No X.509 certificate or private-key constant was found in the
application (see `strings.md`, `10-absent-subsystems.md`). (observed / inferred)

## WPP — the Withings command dispatcher (observed)

`libpairing`'s **WPP** (Withings Pairing Protocol) is the application-level command
layer carried over the BLE/iAP link, with a **FRAG FSM** fragmentation layer
(`FRAGFsmSendPacket`, `FRAGFsmOpen success`, offset `0x31F…`/`0x2D…`). The main
loop logs `[WPP] Process cmd=0x%x` and `[WPP] WARNING unknown command received:
%04X` (offset ~`0x2E0…`), so commands are **16-bit codes**.

Observed command names (log strings and `wpp_unpack_*` / `wpp_packsize_*` codec
symbols; the dispatcher resolves the numeric code to these):

| Group | Commands (string evidence) |
| --- | --- |
| Session / setup | `WPP_CMD_PROBE`, `WPP_CMD_CONNECT_REASON`, `WPP_CMD_SETUP_OK`, `WPP_CMD_DISCONNECT`, `scale_session`, `iap_wci` |
| Device info / probe | `probe: Query device info (firmware version, mac address …)`, `probe_challenge`, `probe_challenge_response` |
| Time | `set utc`, `gmt_offset`, `next_gmt_offset`, `dst_change_time` |
| Sensor / sleep | `wsm_mode`, `wsm_valve`, `wsm_motor`, `wsm_pressure_mvt_get`, `wsm_zero_get`, `wsm_raw_data_get`, `wsm_led_control`, `wsm_private_mode`, `WSM_GENERAL_SETTINGS`, `wsm_vasistas_general(_v2)` |
| User / profile | `wsm_user`, `wsd_wsm_user`, `wsd_set_wsm_user_result`, `tracker_user`, `user_secret`, `wpakey` |
| Data retrieval | `wsm_vasistas_get`, `wam_vasistas_*`, `wsd_scan_wsm_result`, `wsd_scan_wsm_finish` |
| Firmware | `[WPP] Process fw update`, `fw type`, `fw size`, `Update not allowed` |
| Power / status | `battery_state`, `wam_status`, `connect_reason` |

Relationship to DexaFix: DexaFix's `pkg/withings` speaks the **Withings scale**
BLE protocol. This dispatcher is **sleep-mat (WPP/iAP) specific** and shares only
the generic WPP framing with the scale line; the `wsm_*` and `wam_*` command set
has no scale-measurement counterpart. (inferred)

## Device key (observed — no value embedded)

Offset `0x32465` holds the **log format string**
`[DEVICE] Device key: %02x:%02x:… (16 bytes)`. This is a potential key-logging
path, but it formats a **per-unit provisioned** 16-byte key; the key itself is
**not** an embedded constant in this stock image. `wpakey` and `user_secret` are
WPP transport fields, not stored constants. No key/cert bytes are present to hash.
(observed)
