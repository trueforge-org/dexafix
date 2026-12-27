# 05 — Bluetooth (WPP) and Wi-Fi setup (ws50_1521_stock)

Offsets are `application.bin` file offsets (load addr = `0x4000 + offset`).
Anchor functions are **inferred** from literal-pool references.

## Bluetooth transport — observed

WS-50 is **Bluetooth Classic** (profile `Transport: Classic`,
`pkg/yow/profile/profile.go:77`). The MCU runs a software BT-Classic stack
**lwbt** (lwIP Bluetooth): `lwbtThread` (`0x5cf0a`), `l2cap_process_sig: cfg
rsp, active pcb->state == L2CAP_CONFIG` (`0x5cd28`). The Broadcom BCM4330
provides the BT controller; the application reports `[DHD_RTOS] ERROR BT FW KO`
(`0x5cfb0`) if the controller firmware fails to load. Apple **iAP** runs over
this link (`Wireless iAP`, `[BT_WPP] Iap link up/down`,
`[iAP] Fail to Send2iPhone`). **Observed.**

## WPP — Withings Pairing/Push Protocol — observed

Commands arrive as `BT_WPP_PKT_RCVD` (`0x5a1..`, string `0x59f1f`) and are
decoded by a dispatcher in the `0x10c7c..0x113e0` cluster (anchor functions
`FUN_00010c7c`, `FUN_00010ea4`, `FUN_000110b4`). The dispatcher logs
`[WPP] Unable to parse arg for command %04x` (`0x5c50b`) and
`[WPP] WARNING unknown command received: %04X` (`0x5c537`) — commands are
16-bit opcodes.

Observed WPP commands and message types (literal strings):

| Off | String | Meaning (inferred) |
| --- | --- | --- |
| `0x5c40d` | `[WPP] WPP_CMD_PROBE received` | device probe/info |
| `0x5c43b` | `[WPP] Process fw update` | firmware update over BT |
| `0x5c454` | `[WPP] WPP_CMD_DISCONNECT received` | disconnect |
| `0x5c60c` | `[WPP] WPP_CMD_CONNECT_REASON received` | connect reason |
| `0x5c633` | `[WPP] WPP_CMD_SETUP_OK received` | setup complete |
| `0x5c868` | `[WPP] received WPP_TYPE_SCALE_SESSION` | scale-session blob |
| `0x5c6a5` | `[WPP] received WPP_TYPE_IFSETTINGS_SET` | network-interface settings |
| `0x5c6d4` | `[WPP] received WPP_TYPE_WIFI_ENABLE` | enable Wi-Fi |
| `0x5c678` | `[WPP] WPP_WIFI_COUNTRY_SET` | set Wi-Fi country |
| `0x5c728` | `[WPP] WPP_WIFI_COUNTRY_GET` | get Wi-Fi country |
| `0x5c4f8` | `[WPP] set utc: %d` | set clock (UTC) |
| `0x5c5b5` | `[WPP] gmt_offset : %d` / `dst_change_time`/`next_gmt_offset` | timezone/DST |

The scale-session path parses a packed session: `[WPP] parsed scale session:
%d <%.*s>` (`0x5c787`), `[WPP] Cannot unpack scale session` (`0x5c7ad`),
`[WPP] process_cmd_scale_session` (`0x5c88e`). Reply assembly uses
`[WPP] replybuf_append_arg: arg too big` (`0x5c3d2`) and fragmentation
`[WPP] FRAGFsmSendPacket failed` (`0x5c4cf`). Pairing is driven from
`wpp_thread` (`0x5ca8e`) / `[WPP] wake up pairing task` (`0x5ca62`); pairing UI
strings `PAIRING REQ` (`0x59a9a`), `Pairing %d` (`0x59c9e`). **Observed**
inventory; argument encodings are **inferred/unknown** (binary, not stringized).

## Wi-Fi setup over HTTP — observed

During setup the scale brings up a Wi-Fi AP + HTTP server (`[WLAP] Run httpd`,
`0x5a611`) and serves CGI endpoints to the companion app/browser:

| Off | Endpoint | Purpose |
| --- | --- | --- |
| `0x5a683` | `/cgi-bin/probe` | device info (`probe_reply` JSON below) |
| `0x5a786` | `/cgi-bin/wifi_scan` | scan for APs |
| `0x5a848` | `/cgi-bin/wifi_connect` | join a chosen AP |

`probe_reply` JSON (off `0x5a692`):
`{"status":0,"body":{"probe_reply":{"name":"%s","mac":"%s","mfg_id":%u,
"bl_version":%u,"soft_version":%u}}}` — leaks name, MAC, mfg id, bootloader and
software version. Scan result JSON (off `0x5a79d`):
`{"ssid":"%s","rssi":%d,"auth_flags":%u}`. Join credentials arrive as
`[WIFICON] ssid=<%s>, passwd=<%s>, token=<%s>` (`0x5a80d`).

## Wi-Fi link security — observed

The auth menu enumerates `open / wep / wpa1 aes / wpa1 tkip aes / wpa2 aes /
wpa2 tkip aes` (`0x5b160`+). WPA key derivation: `[WLT] compute 256-bits wpa
key` (`0x633b2`) uses SHA-1 (PBKDF2, consistent with the SHA-1 constant at
`0x24300`). SSIDs/keys persist in **DbLib** (`set_ssid`/`get_ssid` shell
commands, `0x5b08c`+; `Default SSID not set in DBLib`, `0x5af9d`). **Observed.**
