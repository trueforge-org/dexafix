# Bluetooth and the WPP protocol

Application addresses use base `0x08008000`. The `wireless` section
(kind 12, 78,052 bytes) is an opaque radio blob with no decompile
directory. Its content and architecture are not established here; the
bootloader strings mention wireless firmware and FUS
([boot notes](04-boot-and-firmware-update.md)).

## WPAN host code

The application has WPAN/BLE strings:

- `[WPAN] No Wireless FW !! BLE will not work`, `Start wpan processing
  thread`, `[WPAN] Not enough memory`, `wpan SysStatusNot = %d` and
  `WPANIF`.
- `ble_gatt_restore_cccds: version mismatch, expected %lu, got %lu`,
  `ble_gatt_restore_cccds: buffer too small !`, events
  `ADV_DISABLE_EVT`, `BT_PINCODE_DISPLAY_EVT` and
  `BT_PINCODE_VERIF_SUCCESS_EVT`.
- `l2cap_input: chained pbuf not supported` and the debug peer strings
  `[BT_WPP] Device = %u Techno = %u`, `Device type: iPhone` and
  `Device type: Android`.

The warning `[WPAN] No Wireless FW !! BLE will not work` states that
the application's BLE path depends on the wireless firmware being
present.

## WPP packet path

**Packet dispatcher `FUN_08042340`** (pseudocode read): while
`*(param_2+0x4f0)` is zero it unpacks a header through `FUN_0802CBA0`,
logs `[WPP] WARNING: unable ro unpack packet header :` on failure and
dumps the bytes, otherwise passes the unpacked command to
`FUN_08041DD8`. It logs `[WPP] Process cmd=0x%x` or `[WPP] cmd %d:
ng, ignore.` A successful command can set state `+0x354` to 3 and call
a registered callback at `*(param_2+0x4e8)`. When `+0x4f0` is nonzero
it forwards through `*(param_1+0x38)`.

**Command switch `FUN_08041DD8`** (pseudocode read) handles command
numbers including `0x101`, `0x105`, `0x109`, `0x10F`, `0x112`, `0x128`,
`0x131`, `0x132`, `0x135`, `0x155`, `0x401`, `0x501`, `0x504`, `0x50C`
and `0x50D`. It logs `[WPP] CMD WIFI PARSED`, `[WPP] CMD SCALE PARSED`,
`[WPP] CMD SESSION PARSED`, `Fallback to wpp_lite bridge` and
`[WPP] WARNING unknown command received:`. Its handlers observed in the
decompiled calls are:

- `FUN_08043124`: Wi-Fi settings and scan commands (`0x102`, `0x103`,
  `0x104`, `0x108`, `0x109`). It logs `[WPP] %s received` with the
  command name `WPP_CMD_WIFI_SCAN`, parses `WPP_TYPE_IFSETTINGS_SET`
  and `WPP_TYPE_WIFI_ENABLE`, and logs the parsed values
  (`[WPP] %s %d`, `[WPP] %s %02X %s`).
- `FUN_08044038`: commands `0x105`, `0x10F`, `0x112`, `0x504`, `0x50C`,
  `0x50D`; logs `[WPP] process_cmd_scale_session`,
  `[WPP] received WPP_TYPE_STORED_MEASURE_ACTION, cmd=%d`,
  `[WPP] bad WPP_CMD_STORED_MEASURE received` and `[WPP] WPP_CMD_USER_UNIT
  received`.
- `FUN_08044388`: command `0x10D` and sub-commands `0x100`/`0x112`;
  logs `[WPP] received WPP_TYPE_SCALE_SESSION`, `[WPP] parsed scale
  session: %d <%.*s>`, `[WPP] Start of scale_session`, `[WPP] next pkt in
  scale_session`, `[WPP] End of session (NULL carac)`,
  `[WPP] received WPP_TYPE_NULL` and `[WPP] ERR JSON_parser_done KO`.
- `FUN_080445E8`: table-dispatch helper (12-byte entries containing a
  command id and a function pointer); it calls the matching handler or
  returns `-1`.

The auth/state logs `[WPP] state : AUTH_REQUIRED`,
`[WPP] state : NOAUTH_OR_AUTHED` and `Authentication challenge
requested` appear in the `0x101` path, together with fields `App os`,
`App type`, `App version`, `set utc:`, `dst_change_time:`,
`next_gmt_offset:`, `gmt_offset:`, `fw type =` and `fw size =`.

The protocol names `WPP_TYPE_SCALE_SESSION`,
`WPP_TYPE_STORED_MEASURE_ACTION`, `WPP_TYPE_NULL`, `WPP_CMD_USER_UNIT`,
`WPP_CMD_WIFI_SCAN`, `WPP_TYPE_IFSETTINGS_SET` and
`WPP_TYPE_WIFI_ENABLE` exist as strings, along with
`WPP_CMD_ACCOUNT_SECRET_SET` and `[WPP] WPP_CMD_ACCOUNT_SECRET_SET`.
Some strings are format/log names; the full mapping of every name to a
handler was not traced.

## Account secret and personalization

Strings related to provisioning are `account_secret`, `bad secret`,
`WPP_CMD_ACCOUNT_SECRET_SET`, the console help line `subsadd <id>
<secret>` (with tabs in the image), `csr=`, `hmac=`,
`-----BEGIN CERTIFICATE REQUEST-----` and
`-----END CERTIFICATE REQUEST-----`. The CSR and `hmac=` strings are
referenced from unindexed Thumb code around `0x08034A00` and
`0x08035900`; that code reads DBLIB items 1 and 3 and mixes data into
buffers. The exact provisioning wire format and how the secret is stored
were not traced. The device-information logger `FUN_080344D0` logs
`bl_version=`, `mac=`, `mfg_id=`, `name=`, `secret=`, `mcu_id=`,
`soft_version=`, `commit hash=` and `soft_build=`. The `mac=%s\n` string
belongs to that logger, not to a measurement upload.

## Setup command strings

Console help text exposes `device_setup`:

- `device_setup listen : start scale setup, waiting for wifi or bt
  incomming connections` (spelling as in the image).
- `device_setup btconnect <reason>` with `user_request=0x01,
  device_request=0x02, firmware_update=0x03`.
- `device_setup get_factory_state` (returns 0 when factory state is OFF
  and 1 when ON, says the help text) and `device_setup
  set_factory_state <state>`.
- Event name `SETUP_HTTPD_REQ_RCVD_EVT`.

The host string is stored in DBLIB item 2; `FUN_080459CC` reads it with
a 64-byte buffer, strips `:80` and applies the item `0xD1` beta rewrite
when the total length is below 60
([cloud protocol](08-cloud-protocol.md)). The separate project design
note limits YOW hostnames to 48 bytes
([design §2](../../../../developer/12-yow-design.md)); the firmware
check above is the one visible in the image.

## Relevance to DexaFix

This WPP command path is the counterpart of DexaFix's bridge. The
account-secret and scale-session strings show the enrolment and relay
concepts present on the device; neither was observed on hardware here.
