# 03 — Architecture: RTOS, tasks, libraries

Static analysis. Evidence is the application section's strings
(`sections/application.bin`, load base `0x4000`) and the decompile index
(`decompiled/application/decompile-index.json`). Function bodies are unnamed
(`FUN_xxxxxxxx`); task/role names below come from format strings, not symbols.

## 1. RTOS — observed

**FreeRTOS.** Strings: `----- FREERTOS TASKS -----`, `[FREERTOS] Create task
main failed !`, `***** ENTERING MAINTASK *****`, `Launch TASKS_VIEWER thread`,
`[HDLE_T] task created`. The device exposes a FreeRTOS run-time-stats / task-list
debug command (`TASKS_VIEWER`).

## 2. Task set — observed (from creation/error strings)

| Task (string) | Role (inferred) |
| --- | --- |
| `MAINTASK` | top-level state machine / event manager |
| `acquistion_task`, `[ERROR] Fail to create acquisition task` | sensor sampling (pressure ADC); `[ACQUISITION] Leaving RR HR task event` |
| `[ERROR] Fail to create processing task` | signal processing → sleep stages / HRV |
| `[MAIN] Could not create WiFi update task` | Wi-Fi firmware/update handler |
| `[MAIN] Could not create BT update task` | Bluetooth firmware update (`04-boot-and-update.md`) |
| `[MAIN] Could not create WS update task` | Withings "WS" cloud session task |
| `TASKS_VIEWER` | debug task-list dumper |
| `mdns_thread` (`[MDNS][ERROR] Failed to create mdns_thread task`) | mDNS responder (`_withings-wsm02-bridge`) |

An event-driven core is present (`EVENT_MANAGER_TIMER_UPDATED_EVT`,
`DISCONNECT_AND_REBOOT_EVT`, `MEASURE_FAILED_EVT`, `BT_NOT_PAIRED_EVT`,
`MESSAGE_PROCESSING_PRESSURE`), i.e. a message/event loop dispatches to the
subsystems. (observed strings; exact dispatcher function unnamed.)

## 3. Libraries / components — observed

| Component | Evidence (strings) | Role |
| --- | --- | --- |
| **lwIP** TCP/IP stack | `arp_table[...]`, `ETHARP_STATE_STABLE`, `netconn_recv`, DHCP/ARP assertions | IP networking on the host MCU |
| **httpd** (lwIP-style) | `[HTTPD] …` family (listen/bind/accept/parse GET/POST, 404) | local setup web server (`06-network-protocol.md`) |
| **http_parser** | `HPE_INVALID_HOST`, `HPE_INVALID_VERSION`, `http_parser_execute` | Node-style HTTP parser |
| **mDNS responder** | `[MDNS] mdns_build_host_domain`, `_withings-wsm02-bridge`, `mdns_build_dnssd_domain` | local discovery |
| **Broadcom DHD** (dongle host driver) | `[DHD_RTOS] ERROR BT FW KO`, `SDPCMD CDC driver`, `ioctl version 1` | SDIO driver for the BCM43430 WLAN blob |
| **TLS client + ASN.1/X.509** | `TLS-RSA-WITH-AES-128/256-CBC-SHA/SHA256`, OID descriptors (`rsaEncryption`, `ecdsa-with-SHA256`, `id-sha256`, `RSASSA-PSS`), `AES-128/192/256-{CBC,CTR,ECB}` | HTTPS to the cloud (`07-tls.md`) |
| **Withings DBLIB** (VASISTAS store) | `[DBLIB][ERASEBANK]`, `[DBLIB_PORT] Can't open External Flash`, `Computing Vasistas` | banked time-series DB on external flash (`05-storage-vasistas.md`) |
| **WPP** (Withings Push Protocol v3) | `add wpp v3 RX/TX char`, `[WPP] WPP_CMD_* received` | BLE control protocol (`08-ble-wpp.md`) |

No RTOS/library version string was found beyond the firmware version 1531 and
the Broadcom blob versions. Compiler/toolchain version string: **unknown** for
the application (the bootloader carries a build date `2017-06-21 16:24:45+02:00`,
`sections/bootloader.bin`).

## 4. Call-graph overview — observed (sizes) / inferred (grouping)

Application: **2242 functions**, 271 750 code bytes
(`decompiled/application/decompile-index.json`). Largest functions (candidate
hubs; addresses are load addresses):

| Address | Size (bytes) | Likely role (inferred from nearby strings) |
| --- | --- | --- |
| `0x4df8` | 5312 | large utility / libc-style routine |
| `0x405bc` | 3562 | — |
| `0x21dc8` | 3214 | — |
| `0x6ba8` | 2928 | — |
| `0x77a8` | 2791 | — |
| `0x257c4` | 2627 | — |

Because the image is symbol-less, the call graph is best read per subsystem via
the string cross-references in `strings.md` and the per-subsystem pages
(`04`–`10`). The full per-function list is in
`decompiled/application/decompile-index.json` and `functions.md`.

The wifi section (1412 functions, Broadcom WLAN firmware) and bootloader
(90 functions) are covered in `10-wifi-bluetooth-coprocessors.md` and
`04-boot-and-update.md` respectively.
