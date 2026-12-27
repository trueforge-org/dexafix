# 03 — Software architecture

Everything here is the **application** section unless noted. All function names are
`FUN_<addr>` (fully stripped), so the structure below is reconstructed from
**string evidence** (task names, subsystem log tags) and the MMIO/vector evidence.
String addresses are app addresses (file offset + 0x4000).

## RTOS: FreeRTOS (observed)

- Primitives: `xSemaphoreGive`, `failed to create mem_mutex`, `failed to create
  tcpip_thread mbox`, an `IDLE` task string, "`Task cannot create queue set`".
  These are FreeRTOS idioms → **FreeRTOS** is the kernel (observed/inferred).
- Named tasks/threads seen as strings:
  - `------> ENTERING MAINTASK <-------` — the main application task.
  - `AnimTask` — LCD animation/display task.
  - `iAP2_Task` — Apple iAP2 accessory task (Bluetooth Classic).
  - `lwbtThread` / `[LWBT] thread killed` — the lightweight Bluetooth stack task.
  - `event thread` / `[EVT] evt thread failed` — an event dispatcher.
  - `[BT_WPP] Continue/Stop thread … Thread killed` — the WPP (Withings setup
    protocol) BT worker.
  - `WWD thread` + semaphore — the **Broadcom WICED "WWD" Wi-Fi driver** task
    (host side of the Broadcom radio).
  - `[DHCPD] create thread` — a DHCP server task (for the Wi-Fi-setup soft-AP).

## Networking: lwIP (observed)

A full **lwIP** TCP/IP stack: `netconn`, `tcpip_thread`, `pbuf`, `dhcp_*`, DNS
(`bad dns`, `dns_table`), ARP (`arp_table[...]`), sockets (`lwip_bind/connect/
sendto`), ICMP, UDP, TCP. Used both for the local setup HTTP server and for the
outbound HTTPS cloud session.

## Major subsystems (each has its own page)

| Subsystem | Anchor strings (app addr) | Page |
| --- | --- | --- |
| Boot & firmware update | `[IFLASH]…` ~0x6d3xx, `[BT_UP] Update started` 0x6e862, `currentfw=%d` 0x7c61a | `04-boot-and-firmware-update.md` |
| Storage / external flash (DBLIB) | `dblib_0/1/2`, `[DBLIB_PORT] Can't open External Flash` | `04` / this page |
| Wi-Fi (Broadcom WLAN + WWD) | `RTE (…) on BCM%s`, `WWD thread`, `wl commands:` | `05-wifi-radio.md` |
| Bluetooth / iAP / WPP | `bluetooth_wpp_init_cb` 0x72620, `[iAP]…`, `com.withings.wiScaleNG` 0x7271f | `06-bluetooth-wpp.md` |
| Local Wi-Fi-setup HTTP server | `[HTTPD]…` 0x74b77+, `/cgi-bin/wifi_scan` 0x79b1d | `07-cloud-protocol.md` |
| Withings owner/cloud session | `once` 0x7c35d, `action=new&auth=%s&hash=%s…` 0x7c61a, `ws.withings.net` 0x7bdf8 | `07-cloud-protocol.md` |
| TLS | `TLS-RSA-WITH-AES-…` 0x7d8af, `[WITHINGS] swap rsa keys` 0x7bf8f | `08-tls.md` |
| Measurement / body composition / PWV | `calc <sex> <mod_z>…` 0x6983f, `PWV#%ld` 0x730ff, `Heart_rate` 0x73194 | `10-measurement-body.md` |
| Display / LCD UI | `LCD_ST7567A`/`LCD_UC1601` 0x70f74, `WBS04SCREEN` 0x6eaaf, `AnimTask` | `11-display-and-ui.md` |
| User recognition | `init_and_handle_users` 0x779a3, `[WEIGHT] Choosing between %3s and %3s` 0x77433 | `12-user-recognition.md` |
| Console / UART & peripherals (ADC/RTC/charger) | `rtc command`, `[CHGR]…`, `----- ADC0 Channel A -----` 0x70fe2 | `13-console-and-peripherals.md` |

## Call-graph overview (coverage, not shape)

The decompile covered **2450/2450** application functions, **1411/1411** wifi (1
failed), **82/82** bootloader (`decompiled/<section>/decompile-index.json`). The
application holds 310584 bytes of code across 2450 functions (avg ~127 B;
434 functions < 16 B — thunks/veneers). The largest application function is
`FUN_00007a80` (0x14C0 bytes, highly non-contiguous, 12 ranges) — likely a large
dispatcher/parser. A precise cross-function call graph was not retained as a
single artifact; per-function callers/callees can be re-derived with REA
(`procedure_callers`/`procedure_callees`) if needed. See `functions.md` for the
full enumeration and the largest functions per section.

## Libraries / provenance summary

| Component | Identity | Evidence | Confidence |
| --- | --- | --- | --- |
| Kernel | FreeRTOS | semaphore/mutex/queue/IDLE strings | inferred (strong) |
| TCP/IP | lwIP | netconn/pbuf/dhcp/tcpip_thread strings | observed |
| Wi-Fi driver | Broadcom WICED **WWD** | `WWD thread`, `wl commands`, `RTE on BCM` | observed |
| Wi-Fi radio | Broadcom BCM 802.11 (wifi section) | `05-wifi-radio.md` | observed |
| BT controller | Broadcom **BCM4343A1** (bluetooth section) | string in bluetooth.bin | observed |
| BT host stack | "LWBT" lightweight BT + Apple **iAP/iAP2** | `lwbtThread`, `iAP2_Task` | observed |
| TLS/X.509 | RSA/ECDSA X.509 ("wslib"/DBLIB keys) | `08-tls.md` | observed |
| HTTP parser | nodejs-style `http_parser` | `http_parser_execute rc=%d` | observed |
| Exact versions | **unknown** | no version strings found for FreeRTOS/lwIP | unknown |
