# strings.md — notable strings (ws50_1521_stock)

Counts from `evidence/<section>/001-inspect_file_strings.json`; the notable
strings below were extracted directly from `sections/<section>.bin` with
offsets (`strings -t x`). Load address in the application = `0x4000 + offset`.
All strings are **data**; several are debug/log format strings, not live URLs
or commands.

| Section | String count | Encodings |
| --- | --- | --- |
| application | 7289 | utf-8 7266, utf-16le 23 |
| wifi | 2438 | utf-8 2434, utf-16le 4 |
| bluetooth | 591 | utf-8 570, utf-16le 21 |
| bootloader | 190 | utf-8 187, utf-16le 3 (all code false-positives) |

## Identity / build (application)

| Offset | String |
| --- | --- |
| `0x59e3d` | `Withings WS50` |
| `0x59bd6` | `WS50SCREEN` |
| `0x5ed5c` | `com.withings.wbs02.config` |
| `0x5efd8` / `0x5f009` | `com.withings.wiScaleNG` / `com.withings.wiScaleNG7` |
| `0x65924` | `[Withings] Compile date : Mon Mar  9 16:00:49 CET 2015 on bbrac-Precision-M4600` |

## Cloud / owner protocol (application)

See `04-cloud-protocol.md` for the full table. Key anchors: `http://%s/%s`
(`0x5d8fd`), `action=new&auth=%s&hash=%s&…&currentfw=%d&batterylvl=%d&…`
(`0x5d882`), `once` (`0x5ddec`), `action=create&sessionid=%s&sessionidaccount=%s`
(`0x5d9ab`), `action=batchstore` (`0x5db47`), `{"measuregrps":[` (`0x5d7de`),
`Withings UserAgent` (`0x5d977`), `v2/measure` (`0x5dbf9`),
`[DEVICE] Device key: %02x:…` (`0x5d2b6`). **No `https`, TLS, cert strings.**

## Bluetooth / WPP (application)

`BT_WPP_PKT_RCVD` (`0x59f1f`), `[WPP] WARNING unknown command received: %04X`
(`0x5c537`), `WPP_CMD_PROBE`/`DISCONNECT`/`CONNECT_REASON`/`SETUP_OK`,
`WPP_TYPE_SCALE_SESSION` (`0x5c868`), `WPP_TYPE_WIFI_ENABLE` (`0x5c6d4`),
`WPP_WIFI_COUNTRY_SET/GET`, `Wireless iAP`, `[iAP] Fail to Send2iPhone`,
`l2cap_process_sig` (`0x5cd28`), `lwbtThread` (`0x5cf0a`). See
`05-bluetooth-wpp-and-wifi.md`.

## Wi-Fi setup / HTTP (application)

`/cgi-bin/probe` (`0x5a683`), `/cgi-bin/wifi_scan` (`0x5a786`),
`/cgi-bin/wifi_connect` (`0x5a848`), `probe_reply` JSON (`0x5a692`),
`{"ssid":"%s","rssi":%d,"auth_flags":%u}` (`0x5a79d`),
`[WIFICON] ssid=<%s>, passwd=<%s>, token=<%s>` (`0x5a80d`), `[HTTPD] …`,
`http_parser_execute` (`0x5bbac`), `[WLT] compute 256-bits wpa key` (`0x633b2`).

## Measurement / display / storage / power / console (application)

`[AFFINE] %03.3f kg <-> %.1f adc` (`0x5e96e`), `measures_left_z`/`right_z`
(`0x5b854`/`0x5b95b`), `[SCALE] Weight detector task created` (`0x5a457`),
`* MEASURE CO2: OBTAINED *` (`0x5dc3f`); `ScreenTask` (`0x6171a`), `[LCD]`
(`0x5a074`); `[INITDBLIB] Copying Bank2 on Bank1` (`0x5e326`),
`Erasing DbLib 1 and DbLib 2` (`0x59c71`); `go in VLLS standby mode…`
(`0x5ba56`); `UART IS CONNECTED` (`0x59acf`), `shell>` (`0x5ac53`),
`read/write <addr>` (`0x5ae88`/`0x5ae9d`).

## Radio blobs

- wifi.bin: `4330b2-roml/sdio-g-idsup-idauth-pno Version: 5.90.195.104 CRC:
  d93cb1ab Date: Mon 2012-08-27 22:14:27 PDT FWID 01-99870f48`,
  `Broadcom BCM%04x 802.11 Wireless Controller`, `Broadcom SDPCMD CDC driver`.
- bluetooth.bin: ARM Thumb code, no clear identity banner (BT controller image).

## Prompt-injection note

No string in this image instructs an agent to run, fetch, install or send
anything. The `read`/`write`/`join`/`power`/`cal` tokens are the device's own
UART-shell command names (data), and the `action=…`, `cgi-bin` and `http://`
strings are the scale's own protocol/log formats — none were acted on.
