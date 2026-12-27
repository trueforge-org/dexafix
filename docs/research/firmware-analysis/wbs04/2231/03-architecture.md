# Architecture overview — WBS04 2231

Status markers as in `02-memory-and-boot.md`.

## Process / chip layout

Three separate pieces of code run on (at least) two separate chips:

1. **Application** (`application` section, main MCU, Cortex-M, base `0x4000`) — the scale's own
   firmware: measurement pipeline, screen/UI, BLE command dispatcher (WPP), Wi-Fi sync client,
   Withings cloud HTTP(S) client, bootloader hand-off. 2800 functions decompiled (2800/2801
   written, 1 external thunk — see `functions.md`).
2. **wifi co-processor firmware** (`wifi` section) — Broadcom/Cypress BCM43430-family combo-chip
   WLAN "ucode" (ROM extension), version string `"Version: 7.45.45.17"`, `"Ucode Ver:
   1043.2079"`, `"FWID: 01-f3ac5915"`. Runs on the Wi-Fi chip's own internal ARM core, loaded by
   the application at init. 1411/1412 functions decompiled (1 failed — see `functions.md`).
3. **bluetooth co-processor firmware** (`bluetooth` section) — Broadcom **BCM4343A1** BT4.2
   "patch" blob (`"0BCM4343A1 UART 26 MHz Withings WSM02 BT4.2-0119"`), loaded into the combo
   chip's BT core RAM over UART/HCI at runtime. Not independently disassembled as a function
   graph (no Cortex-M vector table found — see `02-memory-and-boot.md`); treated as an opaque
   radio blob per the brief.
4. **bootloader** (`bootloader` section, same main MCU, version 12) — second-stage internal-flash
   bootloader with A/B update + "gold" recovery image fallback. 95/96 functions decompiled
   (1 external thunk).

## RTOS / task structure

- **No FreeRTOS/ThreadX/embOS/ChibiOS/MQX strings or API names were found** in the application
  section (`xTaskCreate`, `vTaskDelay`, `pxCurrentTCB`, etc. all absent). The only RTOS-flavoured
  hit is `"[DHD_RTOS] ERROR BT FW KO"`, which names the Broadcom **DHD** (Dongle Host Driver)
  component, not an RTOS running on the main MCU.
- The code does use its own cooperative/task-like primitives by name: `"[SCREEN] AnimTask task
  created"`, `"[SCREEN] Can't create more task !"`, `"ACTEST"` — consistent with a small in-house
  task/event scheduler rather than a known third-party RTOS. **Inferred**: Withings' own minimal
  kernel (seen across other Withings scale firmware in this family), not independently named here.
  Open question below.
- lwIP is linked for TCP/IP (`lwip_bind`, `lwip_connect`, `lwip_sendto`, `lwip_netconn_do_writemore`,
  ARP table assertions) — **observed**.

## Libraries / versions found

| Library | Evidence | Version |
| --- | --- | --- |
| lwIP | `lwip_bind:`, `lwip_connect:`, ARP assertions | version string not found |
| Broadcom WLAN driver/ucode | `"43430a1-roml/..."`, `"Ucode Ver: 1043.2079"`, `"FWID: 01-f3ac5915"` | wifi fw 7.45.45.17 |
| Broadcom BT patch | `"BCM4343A1 ... BT4.2-0119"` | patch id 0119 |
| TLS stack | strings `"TLS 1.3, client CertificateVerify"`, `"TLS 1.3, server CertificateVerify"`, `"Certificate Verify FAILURE"`, `"[verify_cert] rootca only CA"` show a TLS 1.3-capable client exists; no library name/version string (mbedTLS/wolfSSL/etc.) was found to identify which stack it is | unknown |
| Application build | `"2021-09-24 10:43:02+02:00 on gcolin-laptop"` | — |
| Bootloader build | `"2018-11-27 17:31:50+01:00 on laptop-GCO"` | bootloader v12 |

No libc/newlib banner strings were found either; the C runtime is unidentified.

## Call-graph overview (application)

At this review depth the call graph was sampled by subsystem (see `04-*.md` pages) rather than
exhaustively walked for all 2800 functions — that would need the deeper, interactive REA pass the
brief marks optional. What was established:

- `shell>` command table drives a large dispatch surface reachable over UART: subsystem test/debug
  commands for Wi-Fi (`ap_start`, `ap_start_ent`), Bluetooth sync, backlight, LCD, battery/charger,
  MCU temperature calibration, boot trace, and flash cache — each `shell` command string has a
  description string next to it (e.g. `"calc <sex> <mod_z> <weight> <size> <age> <mode>
  <version>"`), which is a strong, cheap source of **observed** function purposes even without
  reading every callee (see `functions.md` methodology).
- The WPP (BLE) command dispatcher (`WPP_CMD_*` constants) is a second, separate dispatch surface
  reachable from Bluetooth, overlapping the shell's debug surface only in effect (e.g. reboot,
  feature-mask get/set), not in code path.
- The Withings cloud client builds `action=...` query strings (session create/delete/fire,
  `getforscale`, `getforecast`, `batchstore`, the `/once` login hash) and is a third major
  subsystem — see `05-network-protocol.md`.

## Open questions

- Name and provenance of the in-house task scheduler (if any) is not established.
- Which TLS library backs the TLS 1.3 strings.
- Exact toolchain (compiler) is not named by any string found.
