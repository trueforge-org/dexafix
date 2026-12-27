# 07 — Bluetooth and the WPP command protocol (WBS13 stock 1311)

Bluetooth has two layers: the **STM32 radio coprocessor** (the opaque `wireless`
section, BLE link layer, updated via FUS) and the **application-side BLE/WPAN
host + the WPP application protocol**. Addresses are application VAs (base
`0x08008000`).

## BLE host / WPAN

- `[WPAN] No Wireless FW !! BLE will not work`, `Start wpan processing thread`,
  `[WPAN] Not enough memory`, `wpan SysStatusNot = %d`, `WPANIF`. The app talks
  to the radio coprocessor over an interface (`WPANIF`); without the `wireless`
  blob, BLE is dead.
- GATT: `ble_gatt_restore_cccds: version mismatch, expected %lu, got %lu`,
  advertising control events (`ADV_DISABLE_EVT`), pairing/pincode
  (`BT_PINCODE_DISPLAY_EVT`, `BT_PINCODE_VERIF_SUCCESS_EVT`).
- A low-level BLE/L2CAP debug console (`bt` command): `up <mode> (0:NORMAL
  1:MONITOR 2:PING 3:BLE NONCONN 4:NO LE START)`, `ping <addr> <msg>`, `l2ping
  <bdaddr> …`. `l2cap_input: chained pbuf not supported`.
- Peer classification: `[BT_WPP] Device = %u Techno = %u`, `Device type:
  iPhone` / `Device type: Android` — the WPP transport runs over BLE to the
  Withings phone app during setup.

## WPP — the Withings application protocol over BLE

**WPP** is the command/packet protocol the phone app (and the DexaFix bridge, in
YOW terms) speaks to the scale. The dispatcher is clearly identified:

- **Packet dispatcher `FUN_08042340`** (strings `[WPP] Process cmd=0x%x`, `[WPP]
  WARNING: unable to unpack packet header`, `[WPP] cmd %d: ng, ignore.`,
  `[BT_WPP] skip packet, not ready`). It unpacks a packet header via
  `FUN_0802CBA0` (returns a type/characteristic/length/data tuple), then
  dispatches to the command switch `FUN_08041DD8`, and on success raises an
  event and may invoke a registered callback (`*(param_2+0x4e8)`).
- **Command switch `FUN_08041DD8`** handles the stored-measure and session
  commands: `[WPP] received WPP_TYPE_STORED_MEASURE_ACTION, cmd=%d`, `[WPP]
  Unknown stored_measure cmd=%d`, `[WPP] bad WPP_STORED_MEASURE received`,
  `[WPP] WPP_CMD_USER_UNIT received`. It also carries the `appname=WBS13`
  query-string builder used for cloud calls (string
  `%cappliver=%d&appname=WBS13&apppfm=device`).

### Named WPP commands/types (observed)

| Token | Meaning (inferred) |
| --- | --- |
| `WPP_TYPE_SCALE_SESSION` | start a cloud sync session over BLE relay; handler `FUN_08044038` (`[WPP] process_cmd_scale_session`, `[WPP] parsed scale session: %d <%.*s>`, `[WPP] Start of scale_session`, `[WPP] next pkt in scale_session`, `[WPP] End of session (NULL carac)`, `[WPP] Cannot unpack scale session`). The phone relays the scale's HTTP(S) traffic to the cloud when there is no Wi-Fi. |
| `WPP_TYPE_STORED_MEASURE_ACTION` | push/acknowledge buffered readings. |
| `WPP_CMD_USER_UNIT` | set the display units for a user. |
| `WPP_CMD_ACCOUNT_SECRET_SET` | provision the account/scale secret (`account_secret`, console `subsadd <id> <secret>`, debug `%d, id=%u, secret=%s`, `bad secret`). This is how the device's `DBLIB_IE_SECRET` is set. |
| `WPP_*` chunked-update | `[WPP] Process …`, `[WPP] Chunked update different sha1 …`, `[WPP] Fail init chunked update` — firmware update relayed over BLE (see `04-…`). |

### Setup relay (`device_setup`)

The scale exposes a setup surface reachable over BLE **and** over a Wi-Fi SoftAP
HTTP server: `device_setup listen : start scale setup, waiting for wifi or bt
incomming connections`, `device_setup btconnect <reason>` with reasons
`user_request=0x01, device_request=0x02, firmware_update=0x03`,
`get_factory_state`/`set_factory_state`, and `SETUP_HTTPD_REQ_RCVD_EVT`. The
host name limit (`≤48 bytes`) and owner-server configuration described in
`docs/developer/12-yow-design.md` §2 are set through this path (Bluetooth
command `0x170` in YOW's notes; not separately re-derived here).

## Relevance to DexaFix

DexaFix's own bridge (`pkg/yow/bridge/*`) speaks this WPP transport to set up
scales; the firmware side above is the counterpart it talks to. The
account-secret provisioning (`WPP_CMD_ACCOUNT_SECRET_SET`) and the scale-session
relay are the two mechanisms that let a phone/bridge enrol a scale and carry its
cloud traffic.
