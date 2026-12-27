# Software architecture — WBS06 v551 application

All findings in this page are **inferred** from string evidence and a
sample of decompiled pseudocode (`decompiled/application/functions/`); no
symbol table or debug info is present, so nothing here is a confirmed
library version unless a version string is quoted.

## Platform stack (inferred from strings, `strings.md`)

| Layer | Evidence | Note |
| --- | --- | --- |
| RTOS / SDK | `'Could not initialize WWD thread'`, `'[WWD] join: ...'`, `'wifim_res'` | **WWD** = WICED Wi-Fi Driver, Broadcom/Cypress's WICED SDK. The scale's whole application sits on WICED, which bundles a small RTOS, `lwIP`, and the WWD hardware abstraction for BCM43xxx combo chips. |
| TCP/IP | `'lwip_bind: invalid address'`, `'lwip_connect: invalid address'`, `'lwip_sendto: ...'`, `'tcpip_thread'`, `'failed to create tcpip_thread mbox'` | `lwIP`, the TCP/IP stack WICED ships by default. |
| Scheduler | Named tasks in strings: `tcpip_thread`, `lwbtThread`, `event thread`, `iAP2_Task`, `AnimTask`, `ScreenTask`, `wpp_thread`, plus `'in thread mode. LR = '` (a Cortex-M fault/stack dump string) | A preemptive RTOS with named tasks (WICED's default is FreeRTOS on this chip family); the exact RTOS was not pinned down from any `FreeRTOS`/`ThreadX` banner string — **unknown** by name, **inferred** to be FreeRTOS from WICED's usual bundling. |
| TLS / crypto | `'AES-256-CTR'` … `'AES-128-ECB'`, `'id-md5'`, `'id-sha1'`/`'SHA-1'`, `'id-sha224'`…`'id-sha512'`, `'md5WithRSAEncryption'`, `'sha256WithRSAEncryption'`, `'ecdsa-with-SHA256'`, `'TLS-RSA-WITH-AES-128-CBC-SHA256'`, `'TLS-RSA-WITH-AES-256-CBC-SHA256'`, `'TLS-RSA-WITH-AES-128-CBC-SHA'`, `'TLS-RSA-WITH-AES-256-CBC-SHA'`, `'invalid HTTP version'` | A bundled TLS/crypto library with its own OID name table (the `id-*`/`*WithRSAEncryption`/`ecdsa-with-*` strings read like a classic mbedTLS/PolarSSL OID-to-name table) and an HTTP client (`'WSLIB_CURLE_SSL_CONNECT_ERROR'` — the constant name pattern `WSLIB_CURLE_*` mirrors libcurl's `CURLE_*` error codes, so the Withings cloud client ("WSLIB") layers an HTTP(S) client with curl-style error codes over the bundled TLS stack). No version banner string was found for the TLS library — **unknown** exact version. |
| Console / debug shell | Dozens of `<verb> <args> : <help text>` strings (`iflash`, `mcuflash`, `write <offset> <size> <data>`, `adc`, `lcd`, `reset`, `update`, `wifi`, `hcicmd`, `boot_trace`, ...) | A built-in UART debug console/CLI exists with per-command help text; see `06-uart-console.md`. |

## Task / subsystem map (from named threads and subsystem log tag prefixes)

Log-tag prefixes in square brackets are a reliable proxy for subsystem
boundaries in this firmware (observed throughout `strings.md`):

| Tag prefix | Subsystem |
| --- | --- |
| `[WWD]`, `[WDM]`, `[WIFIM]`, `[WIFIMFW]` | Wi-Fi driver / Wi-Fi manager / Wi-Fi firmware-block loader |
| `[WPP]`, `[WLT]` | **WPP** = the scale's own binary command protocol spoken over both Wi-Fi and Bluetooth (`'[WPP] CMD WIFI PARSED'`, `'[WPP] CMD SESSION PARSED'`, Wi-Fi-config and session-management packet types) — see `04-bluetooth.md` and `05-cloud-protocol.md`. |
| `[SMP]`, `[SMPCB]`, `[BT_UP]`, `[BT_WPP]`, `[LWBT]` | Bluetooth LE security-manager / connection-state / BLE WPP transport |
| `[CM]` | **C**onnection **M**anager — the state machine that decides Wi-Fi connect vs. update vs. reboot (`CM_STATE_WIFI_CONNECT`, `CM_STATE_WIFI_UPDATE`, `CM_ERROR_WIFI_FAILURE`, `CM_ERROR_SESSION_FAILURE`) |
| `[WS]`, `[USLIB]`, `[CNLIB]` | **WS** = Withings cloud session client ("WsLib"); **USLIB** = user-measurement storage library; **CNLIB** = connection-establishment library (decides Wi-Fi vs BT path for a measurement upload) |
| `[IFLASH]`, `[FWBLK]` | Internal-flash writer / external-flash firmware-block reader |
| `[iAP]` | Apple "Made for iPhone" accessory protocol (`iAP2_Task`, `Accessory_fw_version`, `Accessory_hw_version`, `Accessory_rf_certification`) — the scale can pair as an MFi accessory, presumably for a direct-to-iPhone measurement path predating the Wi-Fi/cloud path becoming primary. |
| `[SCREEN]`, `AnimTask`, `ScreenTask` | LCD screen state machine and animation task |
| `[LCD]` | Low-level display driver (`LCD_ST7567A`, `LCD_UC1601` — two LCD controller ICs supported, with a fallback path: `'[LCD] fallback to old one uc1601'`) |
| `[WEIGHT]`, `[WEIGHTCORNER]` | Weight-measurement state machine, including a 4-corner/per-load-cell calibration/verification mode (`'full weight verif'`, `'corner weight verif'`) |
| `[ACTEST]` | A factory/production self-test path involving a register called "AC" (`'AC20B probe after reset'`, `'AC register already empty before reset'`) — likely the body-impedance analog front-end's test mode; exact chip identity **unknown**. |
| `[PDB]` | A clock/PLL or ADC/DAC rate-planning module (`'adc_freq'`, `'dac_freq'`, `presc`, `mult`) feeding the weight/impedance measurement chain. |
| `[DHCPD]`, `[EVT]` | A built-in DHCP server (the scale can act as a Wi-Fi AP during setup: `'ap_start [ssid] [channel]'`) and a generic event-dispatch thread. |
| `[GET GOLD]`, `UPDATE BOOT` / `GOLD BOOT` | Bootloader-side update/recovery logic (see `02-memory-and-boot.md`). |

## Call-graph overview (coarse, from the task list — no full call-graph walk was done)

```
entry (0x16E54, reset handler)
  -> RTOS/WICED init -> spawns named tasks:
       tcpip_thread (lwIP)
       event thread            --[EVT]--> Connection Manager [CM] state machine
       WWD thread               --[WWD]/[WDM]--> Wi-Fi join/scan/AP
       wpp_thread               --[WPP]--> binary command protocol (Wi-Fi + BT transports)
       lwbtThread                --[LWBT]/[BT_UP]/[SMP]--> Bluetooth LE stack
       iAP2_Task                 --[iAP]--> MFi accessory protocol
       ScreenTask / AnimTask      --[SCREEN]/[LCD]--> display
       Weight detector task       --[WEIGHT]/[WEIGHTCORNER]--> measurement chain
       DHCPD thread (only in AP/setup mode)
```

`[CM]` (Connection Manager) is the hub: it owns `CM_STATE_WIFI_CONNECT` /
`CM_STATE_WIFI_UPDATE` and triggers `[WS]` (cloud session) calls once Wi-Fi
is up, and can itself trigger a reboot/update (`'[info][CM] UPDATE ->
Trigger system reset'`). This matches the cloud protocol: the firmware
checks for an update (`'[WS] FW update needed at <%s>'`) as part of a normal
measurement-upload session, not as a separate standalone flow.

## Libraries and versions actually found (observed strings only)

| Component | Version / identity string | Where |
| --- | --- | --- |
| Wi-Fi coprocessor firmware (BCM43430A1) | `43430a1-roml/sdio-g-pool-p2p-idsup-idauth-pno-pktfilter-keepalive-aoe-lpc-swdiv-srfast-fuart Version: 7.45.45.17 CRC: 7fde6310 Date: Sun 2016-06-19 22:42:14 PDT Ucode Ver: 1043.2079 FWID: 01-f3ac5915` | `evidence/wifi` (offset `0x58c52`) |
| Bluetooth controller reference design | `BCM4343A1 UART 26 MHz wlbga_ref` | `evidence/bluetooth` (offset `0x62`) |
| Bootloader | `[Withings] Bootloader version : 4`, built `2018-11-27 17:51:39+01:00 on laptop-GCO` | `evidence/bootloader` |
| Application | version 551 (container header); no separate internal build-date string was found in the application section's recovered strings. | `01-container.md` |

No version string was found for WICED/lwIP/the TLS library themselves in
the application section's string list — their presence is established by
API/error-string naming conventions only (table above), not a printed
version.
