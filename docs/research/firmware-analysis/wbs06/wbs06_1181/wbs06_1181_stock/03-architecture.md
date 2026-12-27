# Architecture overview — WBS06 1181

Status markers as in `02-memory-and-boot.md`.

## Process / chip layout

Three separate pieces of code run on (at least) two separate chips:

1. **Application** (`application` section, main MCU, Cortex-M, base `0x4000`) — the scale's own
   firmware: weight measurement pipeline, screen/UI, BLE command dispatcher (WPP), Wi-Fi sync
   client, Withings cloud HTTP(S) client, bootloader hand-off. 2464 functions decompiled
   (2464/2465 written, 1 external thunk — see `functions.md`).
2. **wifi co-processor firmware** (`wifi` section) — Broadcom/Cypress BCM43430-family combo-chip
   WLAN "ucode" (ROM extension), version string `"Version: 7.45.45.17"`, `"Ucode Ver:
   1043.2079"`, `"FWID: 01-f3ac5915"`. Byte-identical to `wbs04_2231_stock/wifi` (same SHA-256).
   Runs on the Wi-Fi chip's own internal ARM core, loaded by the application at init. 1411/1412
   functions decompiled (1 failed — see `functions.md`).
3. **bluetooth co-processor firmware** (`bluetooth` section) — Broadcom **BCM4343A1** BT4.2
   "patch" blob (`"0BCM4343A1 UART 26 MHz Withings WSM02 BT4.2-0119"`), loaded into the combo
   chip's BT core RAM over UART/HCI at runtime. Byte-identical to `wbs04_2231_stock/bluetooth`
   (same SHA-256). Not independently disassembled as a function graph (no Cortex-M vector table
   found — see `02-memory-and-boot.md`); treated as an opaque radio blob per the brief.
4. **bootloader** (`bootloader` section, same main MCU, version 4) — second-stage internal-flash
   bootloader with A/B update + "gold" recovery image fallback, built the same day
   (2018-11-27) as `wbs04_2231_stock`'s bootloader (version 12), on the same build host
   (`laptop-GCO`). 94/95 functions decompiled (1 external thunk).

## RTOS / task structure

- **No FreeRTOS/ThreadX/embOS/ChibiOS/MQX strings or API names were found** in the application
  section (`xTaskCreate`, `vTaskDelay`, `pxCurrentTCB`, etc. all absent) — same conclusion as
  `wbs04_2231_stock`.
- The code uses its own cooperative/task-like primitives by name: `"[SCREEN] AnimTask task
  created"`, `"[SCREEN] Can't create more task !"` — consistent with a small in-house task/event
  scheduler rather than a known third-party RTOS. **Inferred**: Withings' own minimal kernel (seen
  across this firmware family), not independently named here.
- lwIP is linked for TCP/IP (`lwip_bind`, `lwip_connect`, `lwip_sendto`,
  `lwip_netconn_do_writemore`, `Timeout time too long, max is LWIP_UINT32_MAX/4 msecs`) —
  **observed**.

## Libraries / versions found

| Library | Evidence | Version |
| --- | --- | --- |
| lwIP | `lwip_bind:`, `lwip_connect:`, LWIP timeout message | version string not found |
| Broadcom WLAN driver/ucode | `"43430a1-roml/..."`, `"Ucode Ver: 1043.2079"`, `"FWID: 01-f3ac5915"` | wifi fw 7.45.45.17 (shared blob, see `02-memory-and-boot.md`) |
| Broadcom BT patch | `"BCM4343A1 ... BT4.2-0119"` | patch id 0119 (shared blob) |
| TLS stack | strings `"TLS 1.3, client CertificateVerify"`, `"TLS 1.3, server CertificateVerify"`, `"Certificate Verify FAILURE"`, `"[verify_cert] rootca only CA"` show a TLS 1.3-capable client exists; no library name/version string (mbedTLS/wolfSSL/etc.) was found to identify which stack it is | unknown |
| Application build | `"2021-09-24 10:47:31+02:00 on gcolin-laptop"` | version 1181 |
| Bootloader build | `"2018-11-27 17:51:39+01:00 on laptop-GCO"` | bootloader v4 |

No libc/newlib banner strings were found either; the C runtime is unidentified. The application
build host (`gcolin-laptop`) and date (2021-09-24) are close to, but not identical to,
`wbs04_2231_stock`'s application build (`gcolin-laptop`, 2021-09-24 10:43:02+02:00) — same
developer machine, four minutes apart, consistent with both firmwares being built from one shared
source tree in the same release run, each compiled for its own model/version.

## Call-graph overview (application)

At this review depth the call graph was sampled by subsystem (see `04`–`08` pages) rather than
exhaustively walked for all 2464 functions. What was established:

- `shell>` command table drives a large dispatch surface reachable over UART: subsystem test/debug
  commands for Wi-Fi (`ap_start`, `ap_start_ent`), Bluetooth, backlight, LCD, battery/charger, MCU
  temperature calibration, boot trace, and flash cache. Each shell command has a description
  string next to it, which is the cheapest reliable source of **observed** function purposes at
  this depth.
- The WPP (BLE) command dispatcher (`WPP_CMD_*` constants) is a second, separate dispatch surface
  reachable from Bluetooth, overlapping the shell's debug surface only in effect (e.g. reboot,
  feature-mask get/set), not in code path.
- The Withings cloud client builds `action=...` query strings (session create/delete/fire,
  `getforscale`, `getforecast`, `batchstore`, the `/once` login hash) and is a third major
  subsystem — see `05-network-protocol.md`.
- Unlike `wbs04_2231_stock`, **no on-device body-composition formula strings were found**
  (`fat_mass=`, `muscle_mass=`, the `calc <sex> <mod_z> <weight> ...` shell command, and
  `impedance`/`bone`/`hydration` are all absent from this image's strings). A single `muscle`
  string and weight-calibration strings (`CALIB 100 TM`, `CALIB 150 TM`, `CALIB  50 TM`, i.e.
  calibration against known test masses) are present, but not the fat/muscle/bone/water output
  line. This is **consistent with WBS06 being the plain "Withings Body" model** (weight + BMI
  only, no bioimpedance body-composition display), as opposed to the "Body+"/"Body Cardio" models
  that carry that formula — see `08-measurement-display-power.md`.

## Open questions

- Name and provenance of the in-house task scheduler (if any) is not established.
- Which TLS library backs the TLS 1.3 strings.
- Exact toolchain (compiler) is not named by any string found.
- Whether the absence of body-composition strings reflects hardware (no bioimpedance electrodes on
  this SKU) or only a firmware/feature-flag difference on shared hardware — not determined from
  static strings alone.
