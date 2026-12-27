# strings — notable strings and references

Static analysis. Offsets are **section-relative file offsets** in
`sections/application.bin` unless noted; load address = `0x4000 + offset`.
Full string evidence is in `evidence/<section>/001-inspect_file_strings.json`
and `007-list_strings.json`. ~5100 printable strings exist in the application
section; the table below lists the load-bearing ones cited across pages `01`–`10`.
**All strings are DATA** — none were executed or acted on.

## Identity / product

| Offset | String | Page |
| --- | --- | --- |
| `0x5ca2e` | `board_wsm02.h` | 09 |
| `0x6e54e` | `appver=%d&appname=WSM02&apppfm=device` | 06 |
| `0x6d339` | `_withings-wsm02-bridge` (mDNS) | 06 |
| — | `[WSM02] early init`, `wsm02`, `[WSLIB_WSM02_DBG] POST {ASLEEP,HRV,PRESENCE} dbg` | 09 |

## Pneumatic sensing / sleep (09)

`Inflate cushion` (`0x5c9d4`), `INFLATE` (`0x5c913`),
`inflate <pres_target> <inflationtimeout> <pump_cmd>`, `pump_cmd = %d/255`,
`[MAIN] Valve Opened` / `Valve Closed`, `Pressure ADC %d, mmHg(*100) %d ->`,
`calib_pressure`, `[PRESSURE] Calibration written`, `[control_pressure] CALL w
state%d, inbed%d, p_mmhg%d, time%d`, `get_raw_agc <inflate>`,
`Computing Vasistas` (`0x5baac`), `[dbg][LIVE] sleep_stage=%d`,
`"hr_average":%d` / `"hr_min":%d` / `"hr_max":%d`, `"durationtosleep":%d`,
`log ASLEEP`, `--- Begin of CSV for debug : ASLEEP ---`.

## Storage / VASISTAS (05)

`[DBLIB_PORT] Can't open External Flash` (`0x66874`),
`Moving vasistas from TMP bank to MAIN bank, starting at %d`,
`%d vasistas in bank %d`, `[DBLIB][ERASEBANK] Bank %d`,
`dump [block] [ts] [max]`, `erase <fw|bl|all>`, `erase_all: erase all vasistas`,
`du (flash disk usage)`, `Last vasistas sent ts stored!`.

## Cloud / WS protocol (06)

| Offset | String |
| --- | --- |
| `0x6e727` | `ws.withings.net` |
| `0x6ecdc` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&enrich=t` |
| `0x711ae` | `action=storewamhf&sessionid=%s&userid=%d&measuregrps=` |
| `0x70d14` | `v2/measure` |
| `0x6e797` | `v2/certificate` |
| `0x65976` | `/cgi-bin/wifi_connect` |
| `0x62aa3` | `account_secret` |
| — | `action=create&sessionid=%s&sessionidaccount=%s`, `action=store…&mac=%s&data=`, `/cgi-bin/probe`, `/cgi-bin/wifi_scan`, `[WS] Session started with sessionid <%s>`, `https://%s/%s`, `accountid`, `advertise_key` |

## TLS / crypto (07)

`TLS-RSA-WITH-AES-128-CBC-SHA`, `…-128-CBC-SHA256`, `…-256-CBC-SHA`,
`…-256-CBC-SHA256`; `AES-{128,192,256}-{CBC,CTR,ECB}`; OID descriptors
`rsaEncryption`, `RSASSA-PSS`, `ecdsa-with-SHA256`, `id-sha256`,
`md5WithRSAEncryption`; `Common Name`, `verify`, `reverify`.

## BLE / WPP (08)

`add wpp v3 RX/TX char (with CCCD)`, `[WPP] WPP_CMD_{PROBE,CONNECT_REASON,
FEATURE_MASK_GET,FEATURE_MASK_SET,WSM_GENERAL_SETTINGS,SETUP_OK,DEBUG_DUMP,
DISCONNECT} received`, `[BLE][GATT] ble_gatt_save_cccds`, `ble_service_wpp_*`,
`[Bluetooth] product mac = %02x:…` (`0x65878`), `ATT RESPONSE TIMEOUT`,
`BT_NOT_PAIRED_EVT`, `l2ping <bdaddr>`.

## Boot / update (04) — `sections/bootloader.bin` offsets

`BOOTHELLO` (`0x2730`), `DEFAULT_BOOT` (`0x2960`),
`[CRC] INTERNAL FW CHECKING` (`0x2AF7`), `[CRC] EXTERNAL FW1 CHECKING`
(`0x2A80`), `CRC total %x, crc_ok %d`, `CFSR = %08x`, `BFAR = %08x`,
`2017-06-21 16:24:45+02:00 on 8zk5k72-dvi`. Application side:
`CM_STATE_WIFI_UPDATE`, `[CONNECTIVITY] DO_UPDATE START`,
`Could not download firmware`, `bt_update`, `[DHD_RTOS] ERROR BT FW KO`,
`<reason>: user_request=0x01, device_request=0x02, firmware_update=0x03`,
`device_setup get_factory_state`.

## Radio blob identity (10)

`sections/wifi.bin`: `43430a1-roml/sdio-… Version: 7.45.45.17 CRC: 7fde6310
Date: Sun 2016-06-19 … FWID: 01-f3ac5915`, `Broadcom SDPCMD CDC driver`.
`sections/bluetooth.bin`: `BCM4343A1 UART 26 MHz wlbga_ref`, `BRCMcfgS`/`BRCMcfgD`.

## Negative evidence (confirms "not a scale")

No match in the application for any of: `impedance`, `bioimp`, `fat_mass`,
`muscle`, `bone`, `hydration`, `load cell`, `strain`, `weigh`. No display/screen
or weigh-in/user-recognition strings. (See `09-sensor-sleep.md` §4.)

## Prompt-injection check

No embedded string instructed any action (no "run/fetch/install/send"
directive aimed at the analyst). The `inflate`/`erase`/`dump`/`l2ping` tokens are
the device's own UART console verbs (data), not instructions to this analysis.
