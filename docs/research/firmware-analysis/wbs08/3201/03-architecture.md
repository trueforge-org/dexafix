# Architecture, runtime and libraries

## Container sections

<!-- markdownlint-disable MD013 -->

| Section | Kind | Role observed from bytes and strings |
| --- | ---: | --- |
| bootloader | 4 | Boot selection, CRC checks and recovery diagnostics; see [boot notes](04-boot-and-firmware-update.md). |
| application | 1 | Product firmware: tasks, cloud client, TLS, storage, measurement and Bluetooth/WPP. |
| wifi | 13 | WICED/Broadcom WLAN image, byte-identical to WBS13 1311 and WBS05S 171; see [Wi-Fi](06-wifi.md). |
| bluetooth | 14 | Broadcom radio patch/configuration blob: `BRCMcfgS` at section offset `0x07` and a BCM43436S BT 5.2 banner at `0x63`. |

<!-- markdownlint-enable MD013 -->

The earlier analysis treated the application and bootloader as ARM
Thumb; the application link-base evidence is unresolved. The WLAN
and Bluetooth sections are consistent with a Broadcom family of
radio components; the exact host-to-radio handoff is not established by the banners.
See [container format](01-container.md) for the section hashes.

## Runtime and libraries identified by strings

Offsets below are relative to the application section.

- **Tasks and semaphores:** `ENTERING MAINTASK` (`0xA294C`),
  `[SCREEN THREAD]` (`0xA2AF1`), `event thread` (`0xAD97B`), and the
  weight detector task creation log (`0xB28AF`) indicate separate
  RTOS tasks. `Get wifi_join semaphore failed` at `0xA19FB` is a
  synchronization cue. The RTOS implementation is not identified.
- **WICED and lwIP:** the console help `init (init WICED & lwIP)` at
  `0xB6E60`, `mhdTask` at `0xA1FE3` and `tcpip_thread` at `0xBD6B1`
  identify the Wi-Fi and TCP/IP stack from strings.
- **newlib:** a `cortex-toolchain/src/newlib-4.3.0.20230120` source
  path begins at `0xC8725`. The build banner at `0xC92B4` reads
  `2025-10-16 11:07:17+02:00 on psiclet-P15v`. WBS13 1311 names the
  same host (its application offset `0xA2808`), consistent with a
  shared modern Withings source tree, not proof of the same revision.
- **Bluetooth stack:** `lwbtThread` (`0xA9FE5`) and `[LWBT]` logs
  point to the LWBT stack. `[BT_WPP] Stop thread` at `0xAA327`
  identifies a WPP task cue; see [Bluetooth/WPP](07-bluetooth-wpp.md).
- **Connection Manager:** the `CM_ERROR_BATTERY` enum strings begin
  at `0xABFEB`. The strings associate CM with network setup, cloud
  sessions and the battery gate for updates.
- **Shell and plugins:** `shell>` appears at `0xB29EB`. A plugin
  firmware-version check is logged at `0xB396A` and a signature
  failure at `0xB399D`; see
  [display and console](11-display-recognition-console-power.md).

## Subsystem strings and function inventory

| Subsystem | Observed cue and application offset | Notes |
| --- | --- | --- |
| Cloud | `wbs08-bs%s.withings.net` at `0xB187D` | [Cloud protocol](08-cloud-protocol.md) |
| TLS | `ptls_init_ed25519_client_certificate_dynamic:` at `0xAC6AD` | [TLS](09-tls.md) and [client identity](12-client-identity-extraction.md) |
| BLE | `[LWBT] Cannot wait inside lwbt thread` at `0xA9E3C` | [Bluetooth/WPP](07-bluetooth-wpp.md) |
| Measurement | `MAX30009 OK` at `0xA1730`, `ipgbcgecg` help at `0xA1647`, `vascular_age` at `0xA2A87` | [ECG, BIA and other measurements](10-measurement-ecg-bia.md) |
| Display | `[SCREEN THREAD]` at `0xA2AF1`, backlight help at `0xA9626` | [Display and console](11-display-recognition-console-power.md) |
| Storage | `No users in dblib.` at `0xA2CAC`, `[CFS][WARN]` at `0xAB693` | [Storage and flash](05-storage-and-flash.md) |
| Power | `[CHGR] set I` at `0xA2F17`, VLLS help at `0xB3502` | [Power](11-display-recognition-console-power.md) |

The [function inventory](functions.md) records output from the earlier
analysis. Its application counts, boundaries and unresolved entries
are not reliable coverage measures because that run used an unlikely
application link base; see [CPU and boot](02-memory-and-boot.md).
The bootloader inventory likewise depends on its assumed link base.
The [string inventory](strings.md) provides byte-level anchors, not
proof of execution order or runtime reachability.
